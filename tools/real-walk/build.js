// 在仓库外构建走查要用的两份程序：正常的一份，和带断网注入的一份（netfail.go.txt 经 -overlay 编入）。
// 用法：node build.js --out <仓库外的目录>
"use strict";
const fs = require("fs"), path = require("path");
const { execFileSync } = require("child_process");

const REPO = path.resolve(__dirname, "../..");
const at = process.argv.indexOf("--out");
const out = at > 0 && process.argv[at + 1] ? path.resolve(process.argv[at + 1]) : "";
const rel = out ? path.relative(REPO, out) : "";
if (!out || (!rel.startsWith("..") && !path.isAbsolute(rel))) { console.error("用法：node build.js --out <仓库外的目录>"); process.exit(2); }
fs.mkdirSync(out, { recursive: true });

const exe = process.platform === "win32" ? ".exe" : "";
const plain = path.join(out, "MineDeck" + exe), netfail = path.join(out, "MineDeck-netfail" + exe);
// -overlay 要绝对路径，所以这份对照表在构建时生成，放在仓库外。
const overlay = path.join(out, "overlay.json");
fs.writeFileSync(overlay, JSON.stringify({ Replace: { [path.join(REPO, "cmd", "minedeck", "zz_walk_netfail.go")]: path.join(__dirname, "netfail.go.txt") } }));
const go = args => execFileSync("go", args, { cwd: REPO, stdio: "inherit" });
go(["build", "-o", plain, "./cmd/minedeck"]);
go(["build", "-overlay", overlay, "-o", netfail, "./cmd/minedeck"]);
console.log("程序：" + plain + "\n带断网注入的程序：" + netfail);
