"""从 docs/多语言/手机端文案.csv 生成六种语言的资源。

写出 lib/l10n/app_<语言>.arb、安卓的通知文字（res/values*/host.xml）和 iOS 的权限说明
（<语言>.lproj/InfoPlist.strings）。改文字只改 CSV，再在 mobile/ 下运行本脚本。--check 只核对。
"""

import argparse
import csv
import json
import re
import sys
from pathlib import Path
from xml.sax.saxutils import escape

MOBILE = Path(__file__).resolve().parents[1]
TABLE = MOBILE.parent / "docs" / "多语言" / "手机端文案.csv"
LANGUAGES = ["zh", "en", "ja", "ko", "de", "fr"]
NATIVE = {"host_channel": "notifyChannel", "host_preparing": "notifyPreparing",
          "host_running": "notifyRunning", "host_stop": "notifyStop"}
PERMITS = {"NSCameraUsageDescription": "permitCamera", "NSLocalNetworkUsageDescription": "permitNetwork"}
NUMBERS = {"running", "players", "n"}  # 其余参数都是已经排好的文字


def parameters(text):
    return sorted(set(re.findall(r"\{\s*(\w+)\s*[,}]", text)) - {"one", "many", "other"})


def read():
    with TABLE.open(encoding="utf-8-sig", newline="") as file:
        rows = list(csv.DictReader(file))
    problems, seen = [], set()
    for row in rows:
        key = row["键"]
        if key in seen:
            problems.append(f"{key} 重复")
        seen.add(key)
        for lang in LANGUAGES:
            if not row[lang].strip():
                problems.append(f"{key} 缺 {lang}")
            if parameters(row[lang]) != parameters(row["zh"]):
                problems.append(f"{key} 的 {lang} 参数与中文不一致")
    if problems:
        sys.exit("\n".join(problems))
    return rows


def outputs(rows):
    skip = {*NATIVE.values(), *PERMITS.values()}
    for lang in LANGUAGES:
        arb = {"@@locale": lang}
        for row in rows:
            key = row["键"]
            if key in skip:
                continue
            arb[key] = row[lang]
            if lang == "zh":
                meta = {"description": row["用途"]}
                if names := parameters(row["zh"]):
                    meta["placeholders"] = {n: {"type": "int" if n in NUMBERS else "String"} for n in names}
                arb["@" + key] = meta
        yield MOBILE / "lib" / "l10n" / f"app_{lang}.arb", json.dumps(arb, ensure_ascii=False, indent=2) + "\n"

        text = {row["键"]: row[lang] for row in rows}
        folder = "values" if lang == "en" else f"values-{lang}"
        lines = "".join(f'    <string name="{name}">{escape(text[key]).replace(chr(39), chr(92) + chr(39))}</string>\n'
                        for name, key in NATIVE.items())
        yield (MOBILE / "android/app/src/main/res" / folder / "host.xml",
               f"<!-- 由 tool/gen_words.py 生成 -->\n<resources>\n{lines}</resources>\n")
        folder = "zh-Hans" if lang == "zh" else lang
        lines = "".join(f'"{name}" = {json.dumps(text[key], ensure_ascii=False)};\n' for name, key in PERMITS.items())
        yield MOBILE / "ios/Runner" / f"{folder}.lproj" / "InfoPlist.strings", f"/* 由 tool/gen_words.py 生成 */\n{lines}"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    stale = [(path, body) for path, body in outputs(read())
             if not path.exists() or path.read_text(encoding="utf-8").replace("\r\n", "\n") != body]
    for path, body in stale:
        if not args.check:
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(body, encoding="utf-8", newline="\n")
        print("需要重新生成" if args.check else "已写出", path.relative_to(MOBILE))
    sys.exit(1 if args.check and stale else 0)


if __name__ == "__main__":
    main()
