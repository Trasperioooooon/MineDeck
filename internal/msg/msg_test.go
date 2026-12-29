package msg_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"testing"

	"minedeck/internal/msg"
	"minedeck/internal/ops"
)

func TestErrorChainAndWire(t *testing.T) {
	cause := &ops.Error{Code: 409, Err: io.ErrUnexpectedEOF}
	e := msg.Errorf("test.read", msg.Args{"port": msg.ID(25565), "reason": msg.Cause(cause)}, "端口 %d：%w", 25565, cause)
	var status *ops.Error
	if e.Error() != fmt.Errorf("端口 %d：%w", 25565, cause).Error() || errors.Unwrap(e) != cause || !errors.Is(e, io.ErrUnexpectedEOF) || !errors.As(e, &status) || status != cause || ops.CodeOf(e) != 409 {
		t.Fatal(e)
	}
	many := msg.Errorf("test.multi", nil, "%w %w", e, io.EOF)
	if !errors.Is(many, io.EOF) || !errors.Is(many, cause) || errors.Unwrap(many) != nil {
		t.Fatal(many)
	}
	if msg.FromError(fmt.Errorf("补充：%w", e)) != nil {
		t.Fatal("外层说明丢失")
	}
	if msg.With(nil, "test", nil) != nil {
		t.Fatal("nil")
	}
	wrapped := msg.With(errors.New("外层"), "test.outer", msg.Args{"reason": msg.Cause(ops.Wrap(400, e)), "count": 2, "size": msg.Bytes{Bytes: 42}, "nested": msg.New("test.empty", nil, "空")})
	b, err := json.Marshal(msg.FromError(wrapped))
	if err != nil || string(b) != `{"id":"test.outer","args":{"count":2,"nested":{"id":"test.empty"},"reason":{"id":"test.read","args":{"port":"25565","reason":"unexpected EOF"}},"size":{"bytes":42}}}` {
		t.Fatalf("%s %v", b, err)
	}
}
