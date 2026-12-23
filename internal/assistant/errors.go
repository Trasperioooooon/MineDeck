package assistant

import (
	"encoding/json"
	"errors"

	"minedeck/internal/errhint"
	"minedeck/internal/ops"
)

// FormatError 供助手和 MCP 共用。和网页报错一样沿错误链取建议和业务字段；
// 错误码、原文和建议只认操作层，不允许附加字段覆盖。所有内容都按不可信数据处理。
func FormatError(red *Redactor, err error) string {
	if err == nil {
		return ""
	}
	if red == nil {
		red = &Redactor{}
	}
	body := map[string]any{"ok": false, "code": ops.CodeOf(err), "error": err.Error()}
	if hint := errhint.FromError(err); hint != "" {
		body["hint"] = hint
	}
	var extra interface{ ErrorFields() map[string]any }
	if errors.As(err, &extra) {
		for k, v := range extra.ErrorFields() {
			switch k {
			case "ok", "code", "error", "hint", "errHint":
				continue
			}
			body[k] = v
		}
	}
	// 先按字段名和文本脱敏，再限长。长报错不能把修复提示截掉，附加字段无法编码也要保留主错误。
	raw := red.JSON(body)
	if len(raw) <= maxResult && json.Valid([]byte(raw)) {
		return dataBlock(raw)
	}
	body["error"] = clip(red.Text(err.Error()), 8192)
	if hint, ok := body["hint"].(string); ok {
		body["hint"] = clip(red.Text(hint), 2048)
	}
	if raw = red.JSON(body); len(raw) <= maxResult && json.Valid([]byte(raw)) {
		return dataBlock(raw)
	}
	short := map[string]any{"ok": false, "code": body["code"], "error": body["error"], "omitted": "附加信息过长或无法编码，已省略"}
	if hint, ok := body["hint"]; ok {
		short["hint"] = hint
	}
	return FormatResult(red, short)
}
