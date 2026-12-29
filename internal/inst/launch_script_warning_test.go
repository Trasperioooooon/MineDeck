package inst

import (
	"errors"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/launch"
)

func TestRunScriptWarningDoesNotSuggestEmptySave(t *testing.T) {
	msg := runBatNote(errors.New("locked"))
	if !strings.Contains(msg, launch.ScriptName(runtime.GOOS)) || !strings.Contains(msg, "MineDeck") || !strings.Contains(msg, "locked") || strings.Contains(msg, "保存一次") {
		t.Fatalf("应说明暂时通过 MineDeck 启动：%s", msg)
	}
}
