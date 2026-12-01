package transfer

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
)

func makeTransferTestPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	img.Set(1, 1, color.RGBA{R: 50, G: 120, B: 220, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSummarizeStage3Fields(t *testing.T) {
	dir := t.TempDir()
	packPath := filepath.Join(dir, "handover.mdpack")
	f, err := os.Create(packPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	man := Manifest{
		FormatVersion:   FormatVersion,
		Mode:            ModeHandover,
		MineDeckVersion: "3.3.0",
		ExportedAt:      time.Now(),
		Instance: inst.Settings{
			Name:      "交接测试服",
			Core:      mcsrc.CoreFabric,
			MC:        "1.21.4",
			Build:     "0.16.10",
			XmxMB:     4096,
			JavaMajor: 21,
		},
		Core: CoreRef{Core: mcsrc.CoreFabric, MC: "1.21.4", Build: "0.16.10", Kind: "game"},
		Mods: []ModEntry{
			{File: "lithium-0.14.jar", SHA1: strings.Repeat("a", 40), Size: 1024},
			{File: "fabric-api-0.110.jar", SHA1: strings.Repeat("b", 40), Size: 2048},
		},
		Plugins: []ModEntry{
			{File: "demo-plugin.jar", SHA1: strings.Repeat("c", 40), Size: 512},
		},
		WorldBytes: 4096,
	}
	mb, _ := json.Marshal(man)
	writeEntry := func(name string, data []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	writeEntry(manifestName, mb)
	writeEntry(PayloadPrefix+"server.properties", []byte("server-port=25599\nmotd=Hello Handover\n"))
	writeEntry(PayloadPrefix+"eula.txt", []byte("# agreed\neula=true\n"))
	writeEntry(PayloadPrefix+"server-icon.png", makeTransferTestPNG(t))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	sum, err := Summarize(packPath)
	if err != nil {
		t.Fatalf("Summarize 失败: %v", err)
	}
	if !sum.EULA || sum.Port != 25599 || sum.MOTD != "Hello Handover" {
		t.Fatalf("EULA/Port/MOTD 不对: %+v", sum)
	}
	if !strings.HasPrefix(sum.Icon, "data:image/png;base64,") {
		t.Fatalf("应返回 server-icon.png 预览: %+v", sum)
	}
	if !slices.Equal(sum.ModList, []string{"fabric-api-0.110.jar", "lithium-0.14.jar"}) {
		t.Fatalf("ModList 应按字典序排列，实际 %v", sum.ModList)
	}
	if !slices.Equal(sum.PluginList, []string{"demo-plugin.jar"}) {
		t.Fatalf("PluginList 不对: %v", sum.PluginList)
	}
}
