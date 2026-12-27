package hostdlg

import "testing"

func TestDarwinPanels(t *testing.T) {
	clear := RegisterPanels(func(save bool, title, name string) (string, error) {
		if save {
			return name, nil
		}
		return title, nil
	})
	defer clear()
	if !HasWindow() {
		t.Fatal("missing owner")
	}
	if s, err := PickFolder("folder", nil); err != nil || s != "folder" {
		t.Fatal(s, err)
	}
	if s, err := SaveFile("save", "backup.zip", nil); err != nil || s != "backup.zip" {
		t.Fatal(s, err)
	}
	clear()
	if HasWindow() {
		t.Fatal("owner still registered")
	}
}
