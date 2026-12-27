package java

import (
	"archive/tar"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMacRuntimeTargets(t *testing.T) {
	for _, test := range []struct{ arch, adopt, key string }{{"arm64", "aarch64", "mac-os-arm64"}, {"amd64", "x64", "mac-os"}} {
		p := javaPlatform{"darwin", test.arch}
		target, err := p.target()
		if err != nil || target.adoptiumOS != "mac" || target.adoptiumArch != test.adopt || target.archiveExt != ".tar.gz" {
			t.Fatal(target, err)
		}
		if key, err := p.mojangKey(21); err != nil || key != test.key {
			t.Fatal(key, err)
		}
	}
	for _, major := range []int{8, 16} {
		if err := autoInstallErr(major); err == nil || !strings.Contains(err.Error(), "扫描") {
			t.Fatal(err)
		}
	}
	for _, major := range []int{11, 17, 21, 25} {
		if err := autoInstallErr(major); err != nil {
			t.Fatal(err)
		}
	}
}
func TestMacArchiveAliases(t *testing.T) {
	for _, c := range []struct{ name, a, b string }{{"case", "Java", "java"}, {"normalization", "café", "cafe\u0301"}} {
		t.Run(c.name, func(t *testing.T) {
			for _, second := range []string{c.b, c.b + "/bin/java"} {
				raw, _ := makeTarGzBytes(t, true, tarFixtureEntry{name: "jdk/" + c.a, typ: tar.TypeSymlink, linkname: "lib"}, tarFixtureEntry{name: "jdk/" + second, body: "payload"})
				if _, _, err := scanTarGz(context.Background(), writeTempTarGz(t, raw), filepath.Join(t.TempDir(), "jdk")); err == nil {
					t.Fatalf("accepted %s", second)
				}
			}
		})
	}
}

func TestMacMojangBundle(t *testing.T) {
	runtimesIn(t)
	exe := filepath.Join(Dir(21), "jre.bundle", "Contents", "Home", "bin", "java")
	if err := os.MkdirAll(filepath.Dir(exe), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("runtime"), 0700); err != nil {
		t.Fatal(err)
	}
	if got, err := finalize(21); err != nil || got != exe {
		t.Fatalf("Mojang bundle: %q %v", got, err)
	}
}
