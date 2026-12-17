package app

import (
	"context"
	"testing"
	"time"

	"github.com/tk103331/roam/internal/proto"
)

// TestResyncPicksUpWaitingApprovals covers the snapshot restart shared by
// credentials, route changes and resyncs: a request that arrived while no
// stream was live still reaches the transcript, rather than staying
// invisible until the next event.
func TestResyncPicksUpWaitingApprovals(t *testing.T) {
	srv, ts, cfg := startEnv(t)
	tester, session := startApp(t, ts, cfg, nil)
	tester.wait(t, 15*time.Second, func() bool { return session != nil && session.connected }, "the environment to connect")

	// Drop the event stream so only the snapshot path can surface the
	// request: the live stream would otherwise deliver its event.
	session.mu.Lock()
	session.streamCancel()
	session.streamCancel = nil
	session.mu.Unlock()

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go srv.Service.RequestApproval(ctx, proto.ApprovalRequest{
		ThreadID: "thread", Tool: "Bash", Input: map[string]any{"command": "ls"},
	})
	tester.wait(t, 5*time.Second, func() bool {
		return len(srv.Service.PendingApprovals("")) == 1
	}, "the environment to hold the request")

	session.resyncEnvironment(session.client())
	tester.wait(t, 5*time.Second, func() bool {
		return len(session.approvals) == 1 && session.approvals[0].Tool == "Bash"
	}, "the resync to pick up the waiting request")
}
