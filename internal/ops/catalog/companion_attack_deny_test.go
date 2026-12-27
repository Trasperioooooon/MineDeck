package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/companion"
	"minedeck/internal/ops"
)

func TestCompanionAttackDenyEdits(t *testing.T) {
	reg, _, dir := newMusicCatalog(t)
	ui := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	ai := ops.Caller{Source: ops.SrcAssistant, Actor: "本机", Local: true, Session: "s1"}
	edit := func(caller ops.Caller, fields string) (any, error) {
		return reg.Do(context.Background(), caller, "companion.settings.set", ops.Args(`{"inst":"模组服",`+fields+`}`))
	}
	save := func(fields string, want []string, def bool) {
		t.Helper()
		if _, err := edit(ui, fields); err != nil {
			t.Fatal(err)
		}
		got, err := companion.ReadConfig(dir)
		if err != nil || got.DenyDefault != def || got.AttackDeny == nil || !slices.Equal(got.AttackDeny, want) {
			t.Fatalf("保存 %s 后名单 %q，默认 %v：%v", fields, got.AttackDeny, got.DenyDefault, err)
		}
	}

	save(`"attackDeny":["cow","sheep"]`, []string{"minecraft:cow", "minecraft:sheep"}, false)
	const patch = `"removeAttackDeny":["cow","pig"],"addAttackDeny":["goat","minecraft:goat","example:pet"]`
	result, err := edit(ai, patch)
	proposal, ok := result.(*ops.Proposal)
	if err != nil || !ok || proposal.Plan == nil || len(proposal.Plan.Changes) != 1 {
		t.Fatalf("应生成一项改动：%v %v", result, err)
	}
	if change := proposal.Plan.Changes[0]; change.Before != "minecraft:cow、minecraft:sheep" || change.After != "minecraft:sheep、minecraft:goat、example:pet" {
		t.Fatalf("预览应显示合并后的完整名单：%+v", change)
	}
	if err := reg.Reject(ui, proposal.ID, "不改"); err != nil {
		t.Fatal(err)
	}
	// 两个页面都从 cow 和 sheep 开始，分别删掉其一并各加新项。
	save(patch, []string{"minecraft:sheep", "minecraft:goat", "example:pet"}, false)
	save(`"removeAttackDeny":["sheep"],"addAttackDeny":["wolf"]`, []string{"minecraft:goat", "example:pet", "minecraft:wolf"}, false)
	save(`"attackDeny":["cow"],"removeAttackDeny":["minecraft:cow"],"addAttackDeny":["pig"]`, []string{"minecraft:pig"}, false)
	save(`"removeAttackDeny":["pig"]`, []string{}, false)
	save(`"denyDefault":true,"attackDeny":[],"addAttackDeny":["wolf"]`, companion.DefaultAttackDeny, true)
	save(`"addAttackDeny":["villager"],"removeAttackDeny":["unknown"]`, companion.DefaultAttackDeny, true)

	full := make([]string, companion.MaxAttackDeny)
	for i := range full {
		full[i] = fmt.Sprintf("example:mob%d", i)
	}
	raw, _ := json.Marshal(full)
	save(`"attackDeny":`+string(raw), full, false)
	before, err := os.ReadFile(companion.ConfigPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`"addAttackDeny":["Bad Mob"]`, `"removeAttackDeny":["bad!"]`, `"addAttackDeny":["wolf"]`} {
		for _, caller := range []ops.Caller{ai, ui} {
			if _, err := edit(caller, `"maxCompanions":2,`+bad); ops.CodeOf(err) != 400 {
				t.Fatalf("%s：应拒绝 %s，实际 %v", caller.Source, bad, err)
			}
		}
	}
	if after, err := os.ReadFile(companion.ConfigPath(dir)); err != nil || string(after) != string(before) {
		t.Fatalf("整次提交均不应写入：%v", err)
	}
	save(`"removeAttackDeny":["example:mob0"],"addAttackDeny":["wolf","wolf"]`, append(full[1:], "minecraft:wolf"), false)
	if _, err := edit(ui, `"addAttackDeny":["goat"]`); err == nil || !strings.Contains(err.Error(), "最多") {
		t.Fatalf("应说明名单上限：%v", err)
	}
}
