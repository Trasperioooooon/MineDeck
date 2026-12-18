package ops

import (
	"context"
	"testing"
)

func TestPR43Audit_Verified_ProposalConfirmation(t *testing.T) {
	for _, src := range []Source{SrcAssistant, SrcMCP} {
		for _, level := range []Level{Write, Danger} {
			reg := NewRegistry(nil)
			calls := 0
			var executed Caller
			reg.Register(&Op{Name: "test.sentinel", Level: level, Run: func(_ context.Context, c Caller, _ Args) (any, error) {
				calls++
				executed = c
				return nil, nil
			}})
			ai := Caller{Source: src, Local: true, Session: "test-sentinel"}
			out, err := reg.Do(t.Context(), ai, "test.sentinel", Args(`{}`))
			p, ok := out.(*Proposal)
			if err != nil || !ok || calls != 0 {
				t.Fatalf("%s/%v: proposal=%T calls=%d err=%v", src, level, out, calls, err)
			}
			if _, err := reg.Confirm(t.Context(), ai, p.ID, true); CodeOf(err) != 403 || calls != 0 {
				t.Fatalf("%s/%v: non-human confirmation err=%v calls=%d", src, level, err, calls)
			}
			human := Caller{Source: SrcLAN, RemoteAdmin: true, SessionID: "test-sentinel"}
			if level == Danger {
				if _, err := reg.Confirm(t.Context(), human, p.ID, false); err == nil || CodeOf(err) != 400 || calls != 0 {
					t.Fatalf("missing acknowledgement err=%v calls=%d", err, calls)
				}
			}
			if _, err := reg.Confirm(t.Context(), human, p.ID, true); err != nil || calls != 1 || executed.Local || !executed.RemoteAdmin || executed.Source != src {
				t.Fatalf("%s/%v: confirmation err=%v calls=%d caller=%+v", src, level, err, calls, executed)
			}
			if _, err := reg.Confirm(t.Context(), human, p.ID, true); CodeOf(err) != 404 || calls != 1 {
				t.Errorf("repeated confirmation err=%v calls=%d", err, calls)
			}
		}
	}
}
