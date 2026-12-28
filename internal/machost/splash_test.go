package machost

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestMacSplashPNG(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(splashPNG))
	if err != nil {
		t.Fatal(err)
	}
	if got := img.Bounds(); got != image.Rect(0, 0, 280, 188) {
		t.Fatalf("启动画面尺寸错误：%v", got)
	}
	var icon, word image.Rectangle
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			if _, _, _, a := img.At(x, y).RGBA(); a != 0 {
				pixel := image.Rect(x, y, x+1, y+1)
				if y < 96 {
					icon = icon.Union(pixel)
				} else {
					word = word.Union(pixel)
				}
			}
		}
	}
	if icon != image.Rect(92, 0, 188, 96) || word != image.Rect(0, 112, 280, 168) {
		t.Fatalf("图标或字标位置错误：%v，%v", icon, word)
	}
}
