package wrkqd

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lherron/wrkq/internal/config"
	"github.com/lherron/wrkq/internal/db"
	"github.com/lherron/wrkq/internal/nodeauth"
	"github.com/lherron/wrkq/internal/workrpc"
	"github.com/lherron/wrkq/internal/workrpc/bootstrap"
)

// DaemonOptions configures the wrkqd daemon.
type DaemonOptions struct {
	Addr          string
	Unix          string
	Token         string
	DBPath        string
	PIDPath       string
	UnsafeNoToken bool
	// NodeTokens maps bearer tokens to logical nodeIds inline
	// (`nodeId=token,nodeId=token`); NodeTokensFile reads the same grammar
	// from disk. Either one enables per-node identity, which supersedes the
	// shared Token.
	NodeTokens     string
	NodeTokensFile string
	// PollSampleWindow overrides how often a successful sampled poll logs
	// (request_log.go); zero keeps DefaultPollSampleWindow.
	PollSampleWindow time.Duration
}

// ServeDaemon starts the daemon. On SIGHUP it returns the socket for exec
// after all daemon resources have been released.
func ServeDaemon(opts DaemonOptions) (*os.File, error) {
	inherited, err := takeInheritedListener()
	if err != nil {
		return nil, err
	}
	if inherited != nil {
		defer func() { _ = inherited.Close() }()
	}

	cfg, err := config.LoadWithDBOverride(opts.DBPath, true)
	if err != nil {
		return nil, fmt.Errorf("failed to load config: %w", err)
	}

	nodes, err := loadNodeRegistry(opts)
	if err != nil {
		return nil, err
	}

	if cfg.RemoteEndpoint != "" {
		return nil, fmt.Errorf("wrkqd requires a local database path; WRKQ_DB_PATH and --db must not be rpc:// locators")
	}
	if cfg.DBPath == "" {
		return nil, config.MissingDatabasePathError()
	}

	release, err := db.AcquireServingLease(cfg.DBPath)
	if err != nil {
		return nil, err
	}
	defer release()

	database, err := db.Open(cfg.DBPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	if err := database.RequiresMigrationError(); err != nil {
		_ = database.Close()
		return nil, err
	}
	defer func() { _ = database.Close() }()

	if opts.PIDPath != "" {
		if err := writePIDFile(opts.PIDPath); err != nil {
			return nil, err
		}
		defer func() { _ = os.Remove(opts.PIDPath) }()
	}
	api, rpcOpts, err := bootstrap.DaemonServer(database, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize workrpc registry: %w", err)
	}
	rpcOpts.ServerVersion = Version
	rpcOpts.ServerRevision = GitCommit
	// config.yaml errors are ignored on load, so state the list in effect.
	if len(cfg.PullRecipients) > 0 {
		fmt.Fprintf(os.Stderr, "wrkqd: pull recipients: %s\n", strings.Join(cfg.PullRecipients, ", "))
	}
	// Handlers run concurrently and without per-request stdout isolation
	// (T-09997); a stray handler print goes to stderr, as it always did. The
	// request log kept the real stdout (requestLogOut).
	os.Stdout = os.Stderr
	rpcServer := workrpc.NewServer(io.Discard)
	workrpc.RegisterAPI(rpcServer, api, rpcOpts)
	rpcServer.SkipInitializeGate()

	server := &daemonServer{
		db:       database,
		cfg:      cfg,
		token:    opts.Token,
		nodes:    nodes,
		workrpc:  rpcServer,
		rpcToken: opts.Token,
	}
	defer server.startSearchIndexer()()
	if opts.PollSampleWindow > 0 {
		quietPolls.window = opts.PollSampleWindow
	}

	mux := http.NewServeMux()
	server.registerRoutes(mux)

	httpServer := &http.Server{
		ReadTimeout:  workrpc.HTTPResponseTimeout,
		WriteTimeout: workrpc.HTTPResponseTimeout,
	}
	// Shutdown waits for active requests; parked commit waits would otherwise
	// hold it to its deadline on every restart.
	httpServer.RegisterOnShutdown(rpcServer.Drain)

	addr := opts.Addr
	if addr == "" {
		addr = "127.0.0.1:7171"
	}
	if opts.Unix == "" && opts.Token == "" && !nodes.Enabled() && !opts.UnsafeNoToken && !isLoopbackListenAddr(addr) {
		return nil, fmt.Errorf("refusing to bind wrkqd on non-loopback address %s without --token; pass --unsafe-no-token for explicit dev-only override", addr)
	}

	name := listenerMain
	if opts.Unix != "" {
		name = listenerUnix
	} else {
		httpServer.Addr = addr
	}
	listener, err := openDaemonListener(addr, opts.Unix, inherited)
	if err != nil {
		return nil, err
	}
	defer func() { _ = listener.Close() }()
	instance := rand.Text()
	logged := withRequestLog(mux, name)
	httpServer.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Wrkqd-Instance", instance)
		logged.ServeHTTP(w, r)
	})
	return serveHTTPWithSignals(httpServer, listener, name, inherited != nil)
}

func openDaemonListener(addr, unixPath string, inherited *os.File) (net.Listener, error) {
	if inherited != nil {
		listener, err := net.FileListener(inherited)
		_ = inherited.Close()
		if err != nil {
			return nil, fmt.Errorf("failed to adopt inherited listener: %w", err)
		}
		if listener, ok := listener.(*net.UnixListener); ok {
			// FileListener defaults to leaving the path behind. Restore the
			// normal unlink on shutdown unless we hand off again.
			listener.SetUnlinkOnClose(true)
		}
		return listener, nil
	}
	if unixPath != "" {
		_ = os.Remove(unixPath)
		listener, err := net.Listen("unix", unixPath)
		if err != nil {
			return nil, fmt.Errorf("failed to listen on unix socket: %w", err)
		}
		return listener, nil
	}
	return net.Listen("tcp", addr)
}

func isLoopbackListenAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	host = strings.Trim(host, "[]")
	if host == "" || host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func writePIDFile(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("failed to create pid directory: %w", err)
	}
	return os.WriteFile(path, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644)
}

func serveHTTPWithSignals(server *http.Server, listener net.Listener, name string, inherited bool) (*os.File, error) {
	sigCh := make(chan os.Signal, 1)
	signalNotify(sigCh)
	defer signalStop(sigCh)

	data := map[string]string{"listener": name, "address": listener.Addr().String(), "transport": listener.Addr().Network()}
	if inherited {
		data["inherited"] = "true"
	}
	writeHTTPLogLine(requestLogLine{
		Level: "info", Component: "http", Event: "http.listen",
		Data: data,
		TS:   time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	})
	errCh := make(chan error, 1)
	go func() {
		errCh <- server.Serve(listener)
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil, nil
		}
		return nil, err
	case sig := <-sigCh:
		var handoff *os.File
		if sig == syscall.SIGHUP {
			logHandoff("daemon.handoff.begin", data)
			var err error
			handoff, err = duplicateListener(listener)
			if err != nil {
				return nil, fmt.Errorf("failed to duplicate listener for handoff: %w", err)
			}
		}
		err := shutdownHTTP(server, errCh)
		if handoff != nil {
			// shutdownHTTP force-closes active connections at the cap.
			// The duplicate keeps queued connections alive for the new image.
			if errors.Is(err, context.DeadlineExceeded) {
				return handoff, nil
			}
			if err != nil {
				_ = handoff.Close()
				return nil, err
			}
		}
		return handoff, err
	}
}

func shutdownHTTP(server *http.Server, serveErr <-chan error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		_ = server.Close()
		return err
	}
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

var (
	signalNotify = func(ch chan<- os.Signal) {
		signal.Notify(ch, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	}
	signalStop = signal.Stop
)

type daemonServer struct {
	db       *db.DB
	cfg      *config.Config
	token    string
	nodes    *nodeauth.Registry
	workrpc  *workrpc.Server
	rpcToken string
}

// loadNodeRegistry builds the per-node token registry from whichever source
// the operator configured. Configuring both an inline spec and a file is a
// config error rather than a silent precedence rule.
func loadNodeRegistry(opts DaemonOptions) (*nodeauth.Registry, error) {
	spec := strings.TrimSpace(opts.NodeTokens)
	file := strings.TrimSpace(opts.NodeTokensFile)
	switch {
	case spec != "" && file != "":
		return nil, fmt.Errorf("configure node tokens inline or by file, not both")
	case file != "":
		return nodeauth.LoadFile(file)
	case spec != "":
		return nodeauth.ParseSpec(spec)
	default:
		return nil, nil
	}
}
