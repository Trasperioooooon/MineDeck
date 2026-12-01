package relocate

import "testing"

func TestCheckWithEnvLocationsAndDriveFallback(t *testing.T) {
	baseEnv := envProbe{
		tempDir:      `C:\Users\alice\AppData\Local\Temp`,
		desktopDir:   `C:\Users\alice\Desktop`,
		downloadsDir: `C:\Users\alice\Downloads`,
		documentsDir: `C:\Users\alice\Documents`,
		oneDriveDirs: []string{`C:\Users\alice\OneDrive`},
		dDriveKind:   driveFixed,
		dDriveFree:   50 << 30,
	}

	cases := []struct {
		name     string
		mutate   func(*envProbe)
		wantSug  bool
		wantLoc  string
		wantDest string
		wantDD   string
	}{
		{
			name:     "临时目录（压缩包内直接双击）触发 temp",
			mutate:   func(e *envProbe) { e.currentDir = `C:\Users\alice\AppData\Local\Temp\Temp1_MineDeck.zip` },
			wantSug:  true,
			wantLoc:  "temp",
			wantDest: `D:\MineDeck`,
		},
		{
			name:     "下载目录子文件夹也触发 downloads",
			mutate:   func(e *envProbe) { e.currentDir = `C:\Users\alice\Downloads\MineDeck-3.3.0` },
			wantSug:  true,
			wantLoc:  "downloads",
			wantDest: `D:\MineDeck`,
		},
		{
			name:     "OneDrive 任意子层触发 onedrive",
			mutate:   func(e *envProbe) { e.currentDir = `C:\Users\alice\OneDrive\Documents\MC` },
			wantSug:  true,
			wantLoc:  "onedrive",
			wantDest: `D:\MineDeck`,
		},
		{
			name:     "直接放在桌面触发 desktop",
			mutate:   func(e *envProbe) { e.currentDir = `C:\Users\alice\Desktop` },
			wantSug:  true,
			wantLoc:  "desktop",
			wantDest: `D:\MineDeck`,
		},
		{
			name:     "桌面自建子文件夹不触发",
			mutate:   func(e *envProbe) { e.currentDir = `C:\Users\alice\Desktop\MyMC` },
			wantSug:  false,
			wantLoc:  "",
			wantDest: `D:\MineDeck`,
		},
		{
			name:     "直接放在文档触发 documents",
			mutate:   func(e *envProbe) { e.currentDir = `C:\Users\alice\Documents` },
			wantSug:  true,
			wantLoc:  "documents",
			wantDest: `D:\MineDeck`,
		},
		{
			name:     "文档自建子文件夹不触发",
			mutate:   func(e *envProbe) { e.currentDir = `C:\Users\alice\Documents\MineDeck` },
			wantSug:  false,
			wantLoc:  "",
			wantDest: `D:\MineDeck`,
		},
		{
			name:     "盘根目录触发 root",
			mutate:   func(e *envProbe) { e.currentDir = `E:\` },
			wantSug:  true,
			wantLoc:  "root",
			wantDest: `D:\MineDeck`,
		},
		{
			name:     "专门文件夹不触发",
			mutate:   func(e *envProbe) { e.currentDir = `C:\Games\MineDeck` },
			wantSug:  false,
			wantLoc:  "",
			wantDest: `D:\MineDeck`,
		},
		{
			name: "已有 config.json 的老目录不提示搬家",
			mutate: func(e *envProbe) {
				e.currentDir = `C:\Users\alice\Desktop`
				e.hadConfigOnStart = true
			},
			wantSug:  false,
			wantLoc:  "",
			wantDest: `D:\MineDeck`,
		},
		{
			name: "无 D 盘时回退 C 盘并标 none",
			mutate: func(e *envProbe) {
				e.currentDir = `C:\Users\alice\Desktop`
				e.dDriveKind = driveMissing
			},
			wantSug:  true,
			wantLoc:  "desktop",
			wantDest: `C:\MineDeck`,
			wantDD:   "none",
		},
		{
			name: "D 盘为移动盘时回退 C 盘并标 usb",
			mutate: func(e *envProbe) {
				e.currentDir = `C:\Users\alice\Desktop`
				e.dDriveKind = driveOther
			},
			wantSug:  true,
			wantLoc:  "desktop",
			wantDest: `C:\MineDeck`,
			wantDD:   "usb",
		},
		{
			name: "D 盘剩余不足 10 GiB 时回退 C 盘并标 low",
			mutate: func(e *envProbe) {
				e.currentDir = `C:\Users\alice\Desktop`
				e.dDriveFree = 6 << 30
			},
			wantSug:  true,
			wantLoc:  "desktop",
			wantDest: `C:\MineDeck`,
			wantDD:   "low",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := baseEnv
			tc.mutate(&e)
			got := checkWithEnv(e)
			if got.ShouldSuggest != tc.wantSug || got.Loc != tc.wantLoc || got.DestDir != tc.wantDest || got.FallbackReason != tc.wantDD {
				t.Fatalf("checkWithEnv() = %+v; want suggest=%v loc=%q dest=%q dd=%q",
					got, tc.wantSug, tc.wantLoc, tc.wantDest, tc.wantDD)
			}
		})
	}
}
