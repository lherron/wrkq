package rpccli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lherron/wrkq/internal/id"
	"github.com/spf13/cobra"
)

type wrkpGitProject struct {
	Short string
	ID    string
	Slug  string
	Root  string
}

type wrkpGitRef struct {
	LocalRef  string
	LocalSHA  string
	RemoteRef string
	RemoteSHA string
}

// wrkpGitRunner runs one git command in a directory and returns trimmed stdout.
type wrkpGitRunner func(context.Context, string, ...string) (string, error)

type wrkpGitDependencies struct {
	principal func(*cobra.Command) (string, error)
	open      func(*cobra.Command) (Transport, func(), error)
	workdir   func() (string, error)
	hostname  func() (string, error)
	now       func() time.Time
	git       wrkpGitRunner
}

func defaultWrkpGitDependencies() wrkpGitDependencies {
	return wrkpGitDependencies{
		principal: actorFlag,
		open: func(cmd *cobra.Command) (Transport, func(), error) {
			tr, _, closeFn, err := openConfiguredTransport(cmd)
			return tr, closeFn, err
		},
		workdir:  os.Getwd,
		hostname: os.Hostname,
		now:      time.Now,
		git:      runWrkpGitCommand,
	}
}

func newWrkpGitCmd() *cobra.Command {
	deps := defaultWrkpGitDependencies()
	gitCmd := &cobra.Command{Use: "git", Short: "Post best-effort facts from Git hooks"}
	gitCmd.AddCommand(newWrkpGitCommitCmd(deps), newWrkpGitPushCmd(deps))
	return gitCmd
}

func newWrkpGitCommitCmd(deps wrkpGitDependencies) *cobra.Command {
	return &cobra.Command{
		Use: "commit", Short: "Post the current HEAD as a git.commit fact",
		Run: func(cmd *cobra.Command, args []string) {
			runWrkpGitNonBlocking(cmd, func() error {
				if len(args) != 0 {
					return fmt.Errorf("commit accepts no arguments")
				}
				return runWrkpGitCommit(cmd, deps)
			})
		},
	}
}

func newWrkpGitPushCmd(deps wrkpGitDependencies) *cobra.Command {
	cmd := &cobra.Command{
		Use: "push <remote> <url>", Short: "Post pre-push ref transitions as git.push facts",
		Run: func(cmd *cobra.Command, args []string) {
			runWrkpGitNonBlocking(cmd, func() error {
				if len(args) != 2 {
					return fmt.Errorf("push requires <remote> <url>")
				}
				return runWrkpGitPush(cmd, deps, args[0], args[1])
			})
		},
	}
	return cmd
}

func runWrkpGitNonBlocking(cmd *cobra.Command, run func() error) {
	if err := run(); err != nil {
		message := strings.Join(strings.Fields(err.Error()), " ")
		fmt.Fprintf(cmd.ErrOrStderr(), "wrkp git: %s\n", message)
	}
}

func runWrkpGitCommit(cmd *cobra.Command, deps wrkpGitDependencies) error {
	principal, tr, closeFn, project, repo, node, err := prepareWrkpGit(cmd, deps)
	if err != nil {
		return err
	}
	defer closeFn()

	sha, err := deps.git(cmd.Context(), repo, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	shortSHA, err := deps.git(cmd.Context(), repo, "rev-parse", "--short", sha)
	if err != nil {
		return err
	}
	branch, err := deps.git(cmd.Context(), repo, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil {
		branch = "(detached)"
	}
	metadata, err := deps.git(cmd.Context(), repo, "show", "-s", "--format=%s%x00%an <%ae>%x00%cI%x00%P%x00%B", sha)
	if err != nil {
		return err
	}
	parts := strings.SplitN(metadata, "\x00", 5)
	if len(parts) != 5 {
		return fmt.Errorf("unexpected git commit metadata for %s", shortSHA)
	}
	subject, author, committedAt := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
	parents := strings.Fields(parts[3])
	tasks := wrkpGitTaskIDs(parts[4])
	files, insertions, deletions, err := wrkpGitCommitStats(cmd.Context(), deps, repo, sha)
	if err != nil {
		return err
	}
	// D7 order: provenance first, then the identity a reader scans for.
	attributes := []wrkpAttribute{
		{"source", "lefthook"}, {"node", node}, {"sha", sha}, {"branch", branch}, {"author", author},
		{"files_changed", strconv.Itoa(files)}, {"insertions", strconv.Itoa(insertions)},
		{"deletions", strconv.Itoa(deletions)}, {"parents", strings.Join(parents, " ")},
	}
	if len(tasks) > 0 {
		attributes = append(attributes, wrkpAttribute{"tasks", strings.Join(tasks, " ")})
	}
	summary := truncateWrkpGitSummary(fmt.Sprintf("commit %s on %s: %s", shortSHA, branch, subject), 512)
	task := wrkpGitLinkableTask(cmd.Context(), tr, project.Slug, tasks)
	return postWrkpGitFact(cmd, tr, principal, project.Slug, task, "git.commit", summary, attributes, "git.commit:"+sha, committedAt)
}

func runWrkpGitPush(cmd *cobra.Command, deps wrkpGitDependencies, remote, url string, _ ...map[string]any) error {
	refs, err := readWrkpGitRefs(cmd.InOrStdin())
	if err != nil {
		return err
	}
	if len(refs) == 0 {
		return nil
	}
	principal, tr, closeFn, project, repo, node, err := prepareWrkpGit(cmd, deps)
	if err != nil {
		return err
	}
	defer closeFn()

	for _, ref := range refs {
		shape, err := wrkpGitPushShape(cmd.Context(), deps, repo, remote, ref)
		if err != nil {
			return err
		}
		attributes := []wrkpAttribute{
			{"source", "lefthook"}, {"node", node}, {"remote", remote}, {"url", url},
			{"local_ref", ref.LocalRef}, {"local_sha", ref.LocalSHA}, {"remote_ref", ref.RemoteRef},
			{"remote_sha", ref.RemoteSHA}, {"commits", fmt.Sprint(shape.commits)}, {"forced", fmt.Sprint(shape.forced)},
		}
		if len(shape.tasks) > 0 {
			attributes = append(attributes, wrkpAttribute{"tasks", joinWrkpGitTasks(shape.tasks)})
		}
		task := ""
		if shape.tasks != nil {
			task = wrkpGitLinkableTask(cmd.Context(), tr, project.Slug, shape.tasks)
		}
		key := strings.Join([]string{"git.push", remote, url, ref.RemoteRef, ref.RemoteSHA, ref.LocalSHA}, ":")
		if err := postWrkpGitFact(cmd, tr, principal, project.Slug, task, "git.push", shape.summary, attributes, key, deps.now().UTC().Format(time.RFC3339)); err != nil {
			return err
		}
	}
	return nil
}

func prepareWrkpGit(cmd *cobra.Command, deps wrkpGitDependencies) (string, Transport, func(), wrkpGitProject, string, string, error) {
	principal, err := deps.principal(cmd)
	if err != nil {
		return "", nil, nil, wrkpGitProject{}, "", "", err
	}
	repo, err := deps.workdir()
	if err != nil {
		return "", nil, nil, wrkpGitProject{}, "", "", err
	}
	toplevel, err := deps.git(cmd.Context(), repo, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", nil, nil, wrkpGitProject{}, "", "", err
	}
	tr, closeFn, err := deps.open(cmd)
	if err != nil {
		return "", nil, nil, wrkpGitProject{}, "", "", err
	}
	project, err := resolveWrkpGitProject(cmd.Context(), tr, deps.git, repo, toplevel, wrkpProjectOverride(cmd))
	if err != nil {
		closeFn()
		return "", nil, nil, wrkpGitProject{}, "", "", err
	}
	host, err := deps.hostname()
	if err != nil {
		closeFn()
		return "", nil, nil, wrkpGitProject{}, "", "", err
	}
	node := strings.SplitN(host, ".", 2)[0]
	return principal, tr, closeFn, project, toplevel, node, nil
}

func wrkpProjectOverride(cmd *cobra.Command) string {
	value, _ := cmd.Flags().GetString("project")
	return strings.TrimSpace(value)
}

// wrkpGitOwningCheckout returns the main checkout that owns a linked worktree,
// derived from the Git common directory, or "" when there is no trustworthy
// candidate. It only nominates a path: registration still decides whether facts
// may post there. The candidate must be the parent of a ".git" common directory
// and must itself report that path as its top level, so a bare, malformed, or
// inaccessible common directory yields no candidate rather than a guess.
func wrkpGitOwningCheckout(ctx context.Context, git wrkpGitRunner, workdir string) string {
	common, err := git(ctx, workdir, "rev-parse", "--git-common-dir")
	if err != nil || common == "" {
		return ""
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(workdir, common)
	}
	common, err = canonicalWrkpGitRoot(common)
	if err != nil || filepath.Base(common) != ".git" {
		return ""
	}
	candidate := filepath.Dir(common)
	top, err := git(ctx, candidate, "rev-parse", "--show-toplevel")
	if err != nil {
		return ""
	}
	if top, err = canonicalWrkpGitRoot(top); err != nil || top != candidate {
		return ""
	}
	return candidate
}

// resolveWrkpGitProject is the one project lookup for every wrkp producer that
// runs in a checkout (git hooks, just runs). It matches the active checkout's
// top level against registered project roots; only when that matches nothing
// does it ask git, from workdir, for the owning main checkout of a linked
// worktree and match that instead.
func resolveWrkpGitProject(ctx context.Context, tr Transport, git wrkpGitRunner, workdir, toplevel, override string) (wrkpGitProject, error) {
	projects, err := listWrkpGitProjects(ctx, tr)
	if err != nil {
		return wrkpGitProject{}, err
	}
	if override != "" {
		for _, project := range projects {
			if override == project.ID || override == project.Slug {
				return project, nil
			}
		}
		for _, project := range projects {
			if override == project.Short {
				return project, nil
			}
		}
		return wrkpGitProject{}, fmt.Errorf("project %q was not found; skipping", override)
	}
	canonicalTop, err := canonicalWrkpGitRoot(toplevel)
	if err != nil {
		return wrkpGitProject{}, err
	}
	label := toplevel
	matches := wrkpGitRootMatches(projects, canonicalTop)
	if len(matches) == 0 {
		if owner := wrkpGitOwningCheckout(ctx, git, workdir); owner != "" && owner != canonicalTop {
			label = fmt.Sprintf("%s (linked worktree of %s)", toplevel, owner)
			matches = wrkpGitRootMatches(projects, owner)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		return wrkpGitProject{}, fmt.Errorf("%s matches multiple registered project roots; skipping", label)
	}
	return wrkpGitProject{}, fmt.Errorf("%s is not a registered project root; skipping", label)
}

func wrkpGitRootMatches(projects []wrkpGitProject, canonical string) []wrkpGitProject {
	matches := make([]wrkpGitProject, 0, 1)
	for _, project := range projects {
		if project.Root == "" {
			continue
		}
		root, err := canonicalWrkpGitRoot(project.Root)
		if err == nil && root == canonical {
			matches = append(matches, project)
		}
	}
	return matches
}

func listWrkpGitProjects(ctx context.Context, tr Transport) ([]wrkpGitProject, error) {
	projects := []wrkpGitProject{}
	cursor := ""
	for {
		params := map[string]any{"limit": 100}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := tr.Call(ctx, "wrkq.project.listView", params)
		if err != nil {
			return nil, wrkpRPCError(err)
		}
		var view struct {
			Items []projectEntry `json:"items"`
			Next  string         `json:"next_cursor"`
		}
		if err := json.Unmarshal(raw, &view); err != nil {
			return nil, err
		}
		for _, item := range view.Items {
			root := ""
			if item.Root != nil {
				root = *item.Root
			}
			short := ""
			if item.Short != nil {
				short = *item.Short
			}
			projects = append(projects, wrkpGitProject{ID: item.ID, Slug: item.Slug, Root: root, Short: short})
		}
		if view.Next == "" {
			return projects, nil
		}
		cursor = view.Next
	}
}

func canonicalWrkpGitRoot(raw string) (string, error) {
	if raw == "~" || strings.HasPrefix(raw, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if raw == "~" {
			raw = home
		} else {
			raw = filepath.Join(home, strings.TrimPrefix(raw, "~/"))
		}
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	return filepath.Clean(resolved), nil
}

func wrkpGitCommitStats(ctx context.Context, deps wrkpGitDependencies, repo, sha string) (int, int, int, error) {
	raw, err := deps.git(ctx, repo, "show", "--format=", "--numstat", sha)
	if err != nil {
		return 0, 0, 0, err
	}
	files, insertions, deletions := 0, 0, 0
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		files++
		if n, convErr := strconv.Atoi(fields[0]); convErr == nil {
			insertions += n
		}
		if n, convErr := strconv.Atoi(fields[1]); convErr == nil {
			deletions += n
		}
	}
	return files, insertions, deletions, nil
}

type wrkpGitPushResult struct {
	summary string
	commits any
	forced  any
	tasks   []string
}

func wrkpGitPushShape(ctx context.Context, deps wrkpGitDependencies, repo, remote string, ref wrkpGitRef) (wrkpGitPushResult, error) {
	branch := strings.TrimPrefix(ref.RemoteRef, "refs/heads/")
	if branch == ref.RemoteRef {
		branch = strings.TrimPrefix(ref.LocalRef, "refs/heads/")
	}
	if allZeroGitSHA(ref.LocalSHA) {
		return wrkpGitPushResult{summary: fmt.Sprintf("delete %s → %s", branch, remote), commits: 0, forced: false, tasks: []string{}}, nil
	}
	localShort, err := deps.git(ctx, repo, "rev-parse", "--short", ref.LocalSHA)
	if err != nil {
		return wrkpGitPushResult{}, err
	}
	if allZeroGitSHA(ref.RemoteSHA) {
		// A new branch shares history with the remote; count only what the push
		// adds, or the range spans the whole repository.
		count, tasks, err := wrkpGitRange(ctx, deps, repo, ref.LocalSHA, "--not", "--remotes="+remote)
		if err != nil {
			return wrkpGitPushResult{}, err
		}
		return wrkpGitPushResult{
			summary: fmt.Sprintf("push %s (new branch, %d commits) → %s", branch, count, remote),
			commits: count, forced: false, tasks: tasks,
		}, nil
	}
	if _, err := deps.git(ctx, repo, "cat-file", "-e", ref.RemoteSHA+"^{commit}"); err != nil {
		remoteShort := shortWrkpGitSHA(ref.RemoteSHA)
		return wrkpGitPushResult{
			summary: fmt.Sprintf("push %s %s..%s (unknown count) → %s", branch, remoteShort, localShort, remote),
			commits: nil, forced: nil, tasks: nil,
		}, nil
	}
	remoteShort, err := deps.git(ctx, repo, "rev-parse", "--short", ref.RemoteSHA)
	if err != nil {
		return wrkpGitPushResult{}, err
	}
	count, tasks, err := wrkpGitRange(ctx, deps, repo, ref.RemoteSHA+".."+ref.LocalSHA)
	if err != nil {
		return wrkpGitPushResult{}, err
	}
	_, ancestorErr := deps.git(ctx, repo, "merge-base", "--is-ancestor", ref.RemoteSHA, ref.LocalSHA)
	forced := false
	if ancestorErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(ancestorErr, &exitErr) || exitErr.ExitCode() != 1 {
			return wrkpGitPushResult{}, ancestorErr
		}
		forced = true
	}
	verb := "push"
	if forced {
		verb = "force-push"
	}
	return wrkpGitPushResult{
		summary: fmt.Sprintf("%s %s %s..%s (%d commits) → %s", verb, branch, remoteShort, localShort, count, remote),
		commits: count, forced: forced, tasks: tasks,
	}, nil
}

func wrkpGitRange(ctx context.Context, deps wrkpGitDependencies, repo string, revision ...string) (int, []string, error) {
	rawCount, err := deps.git(ctx, repo, append([]string{"rev-list", "--count"}, revision...)...)
	if err != nil {
		return 0, nil, err
	}
	count, err := strconv.Atoi(strings.TrimSpace(rawCount))
	if err != nil {
		return 0, nil, fmt.Errorf("invalid git commit count %q", rawCount)
	}
	messages, err := deps.git(ctx, repo, append([]string{"log", "--format=%B%x00"}, revision...)...)
	if err != nil {
		return 0, nil, err
	}
	return count, wrkpGitTaskIDs(messages), nil
}

func readWrkpGitRefs(r io.Reader) ([]wrkpGitRef, error) {
	refs := []wrkpGitRef{}
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 4 {
			return nil, fmt.Errorf("invalid pre-push ref line %q", line)
		}
		refs = append(refs, wrkpGitRef{LocalRef: fields[0], LocalSHA: fields[1], RemoteRef: fields[2], RemoteSHA: fields[3]})
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return refs, nil
}

func wrkpGitTaskIDs(message string) []string {
	found := id.FindTaskIDs(message)
	seen := map[string]bool{}
	result := make([]string, 0, len(found))
	for _, task := range found {
		if !seen[task] {
			seen[task] = true
			result = append(result, task)
		}
	}
	return result
}

func wrkpGitLinkableTask(ctx context.Context, tr Transport, projectSlug string, tasks []string) string {
	if len(tasks) != 1 {
		return ""
	}
	raw, err := tr.Call(ctx, "wrkq.task.catView", map[string]any{"task": tasks[0], "includeComments": false})
	if err != nil {
		return ""
	}
	var task struct {
		ID   string `json:"id"`
		Path string `json:"path"`
	}
	if json.Unmarshal(raw, &task) != nil || strings.SplitN(task.Path, "/", 2)[0] != projectSlug {
		return ""
	}
	return task.ID
}

func postWrkpGitFact(cmd *cobra.Command, tr Transport, principal, project, task, eventType, summary string, attributes []wrkpAttribute, key, occurredAt string) error {
	params := map[string]any{
		"project": project, "type": eventType, "summary": summary, "attributes": encodeWrkpAttributes(attributes),
		"idempotencyKey": key, "occurredAt": occurredAt,
	}
	if principal != "" {
		params["principalRef"] = principal
	}
	if task != "" {
		params["task"] = task
	}
	if scopeRef := wrkcScopeRef(cmd); scopeRef != "" {
		params["scopeRef"] = scopeRef
	}
	raw, err := tr.Call(cmd.Context(), "wrkq.projectEvent.post", params)
	if err != nil {
		return wrkpRPCError(err)
	}
	var result struct {
		UUID    string `json:"uuid"`
		Created bool   `json:"created"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return err
	}
	if wrkpJSON(cmd) {
		return encodeJSONIndent(cmd, result)
	}
	if result.Created {
		fmt.Fprintln(cmd.OutOrStdout(), result.UUID)
	} else {
		fmt.Fprintf(cmd.OutOrStdout(), "%s (existing)\n", result.UUID)
	}
	return nil
}

// joinWrkpGitTasks keeps whole task ids within wrkp's 1024-byte attribute
// value limit, so a wide push range still records its fact.
func joinWrkpGitTasks(tasks []string) string {
	const limit = 1024
	var b strings.Builder
	for _, task := range tasks {
		if b.Len()+len(task)+1 > limit {
			break
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(task)
	}
	return b.String()
}

func truncateWrkpGitSummary(value string, maxRunes int) string {
	if utf8.RuneCountInString(value) <= maxRunes {
		return value
	}
	runes := []rune(value)
	return string(runes[:maxRunes])
}

func allZeroGitSHA(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r != '0' {
			return false
		}
	}
	return true
}

func shortWrkpGitSHA(value string) string {
	if len(value) <= 7 {
		return value
	}
	return value[:7]
}

func runWrkpGitCommand(ctx context.Context, dir string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, "git", args...)
	command.Dir = dir
	var stdout, stderr strings.Builder
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		if message := strings.TrimSpace(stderr.String()); message != "" {
			return "", fmt.Errorf("git %s: %s: %w", strings.Join(args, " "), message, err)
		}
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(stdout.String()), nil
}
