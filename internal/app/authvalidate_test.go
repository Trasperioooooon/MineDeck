package app

import (
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestValidateAccessPassword(t *testing.T) {
	bad := []struct {
		name string
		pw   string
	}{
		{"too short", "Ab1!short"},
		{"11 chars", "Abcdefg123!"},
		{"too long 73 bytes", strings.Repeat("A1!", 24) + "x"},
		{"nul byte", "ValidPass123\x00!"},
		{"single class 14 chars", "abcdefghjklmnp"},
		{"digits only 15 chars", "928374651029384"},
		{"digits sequential 16 chars", "1234567890123456"},
		{"single char repeat 16", strings.Repeat("a", 16)},
		{"two char repeat 16", strings.Repeat("ab", 8)},
		{"three char repeat 18", strings.Repeat("xyz", 6)},
		{"weak minedeck+digits", "MineDeck2026!"},
		{"weak minecraft+digits", "minecraft_2025"},
		{"weak password+digits", "Password1234!"},
		{"weak admin+digits", "admin!202601"},
		{"sequential digits", "Alpha!123456!"},
		{"keyboard walk", "Alpha!qwerty!"},
		{"cjk 8 runes 12 bytes", "测试Test1!"},
		{"alpha sequence", "abcdef-Xy12!"},
		{"keyboard walk 1q2w3e4r", "1q2w3e4r-AbCd"},
		{"newline control char", "ValidPass123\n!"},
	}
	for _, tc := range bad {
		if err := ValidateAccessPassword(tc.pw); err == nil {
			t.Errorf("%s (%q) 应当被拒绝", tc.name, tc.pw)
		}
	}

	good := []string{
		"Lan-Secret-9c1d",
		"correcthorsebatterystaple",
		"V#9mKp2!zQr8",
		"Server#Guard_2026",
		"lan-secret-pw-9c1d",
	}
	for _, pw := range good {
		if err := ValidateAccessPassword(pw); err != nil {
			t.Errorf("合法口令 %q 被误拒：%v", pw, err)
		}
	}

	hash, err := HashAccessPassword("Server#Guard_2026")
	if err != nil {
		t.Fatalf("HashAccessPassword：%v", err)
	}
	cost, err := bcrypt.Cost([]byte(hash))
	if err != nil || cost != AccessPasswordBcryptCost {
		t.Fatalf("bcrypt cost=%d err=%v，期望 %d", cost, err, AccessPasswordBcryptCost)
	}
}
