//go:build wrkq_local

package workrpc

import (
	"context"
	"testing"
)

func TestCallerHTTPLifecycle(t *testing.T) {
	s := &Server{}
	for _, method := range []string{"rpc.shutdown", "rpc.exit"} {
		r, ok := s.HandleRequest(context.Background(), Request{ID: []byte("1"), Method: method})
		if !ok || r.Error == nil || s.shutdown {
			t.Errorf("%s: %+v shutdown=%v", method, r, s.shutdown)
		}
	}
}
