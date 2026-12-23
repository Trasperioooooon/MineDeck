package worldimport

import "testing"

func TestImportStepsHasFourSteps(t *testing.T) {
	if len(importSteps) != 4 {
		t.Fatalf("importSteps 应为 4 步（B4-10 去掉第五步「完成」），实际 %d 步：%v", len(importSteps), importSteps)
	}
	for _, s := range importSteps {
		if s == "完成" {
			t.Errorf("importSteps 不应再包含「完成」：%v", importSteps)
		}
	}
}
