"""为 Android 本机开服生成 ARM64 运行时资源。不得将生成物提交到仓库。"""

import argparse
import hashlib
import io
import os
from pathlib import Path, PurePosixPath
import shutil
import subprocess
import tarfile
import tempfile
import urllib.request
import zipfile

ROOT = Path(__file__).resolve().parents[1]
ARCHIVE = "jre-21-aarch64.tar.xz"
RELEASE = "https://github.com/Project-crafting/openjdk-android-hostcraft/releases/download/openjdk-2026.11.01-0456/"
DIGEST = "c08cfde14f20ea23df983389beb525e556585dad467f434315a2094d2add3f2f"
OUTPUT = ROOT / ".dart_tool" / "host-runtime"
ABI = "arm64-v8a"


def verified(path):
    if path is None:
        path = OUTPUT / ARCHIVE
    if not path.exists() and path == OUTPUT / ARCHIVE:
        with urllib.request.urlopen(RELEASE + ARCHIVE, timeout=120) as response:
            data = response.read(30_000_001)
    else:
        data = path.read_bytes()
    if hashlib.sha256(data).hexdigest() != DIGEST:
        raise ValueError("Android JRE 21 校验失败")
    # 手动提供的离线归档也供下一次 Gradle 构建使用。
    if path != OUTPUT / ARCHIVE or not path.exists():
        (OUTPUT / ARCHIVE).write_bytes(data)
    return data


def assemble(path, ndk):
    native = OUTPUT / "jni" / ABI
    assets = OUTPUT / "assets" / "host"
    native.mkdir(parents=True, exist_ok=True)
    assets.mkdir(parents=True, exist_ok=True)
    # 启动程序由 Android 包管理器安装，JRE 数据随 assets 提供。
    # 链接布局和 HotSpot 实际库位置的要求见 EmbeddedJava.kt。
    links = []
    with tarfile.open(fileobj=io.BytesIO(verified(path)), mode="r:xz") as archive, zipfile.ZipFile(
        assets / "runtime.zip", "w", compression=zipfile.ZIP_DEFLATED, compresslevel=6
    ) as z:
        for member in archive:
            if member.isdir():
                continue
            rel = PurePosixPath(member.name).relative_to("java-21-openjdk")
            if not member.isfile() or ".." in rel.parts or "\\" in str(rel):
                raise ValueError("运行包包含非预期文件")
            if str(rel).startswith(("lib/fonts/", "bin/")) and str(rel) != "bin/java":
                continue
            if str(rel) in ("lib/jexec", "lib/jspawnhelper"):
                continue
            data = archive.extractfile(member).read()
            if data[:4] == b"\x7fELF":
                if data[4:6] != b"\x02\x01" or data[18:20] != b"\xb7\x00":
                    raise ValueError("运行包架构不匹配")
                name = "libmdjava.so" if str(rel) == "bin/java" else rel.name
                if not name.startswith("lib") or not name.endswith(".so"):
                    raise ValueError(f"非预期原生库 {name}")
                (native / name).write_bytes(data)
                links.append(f"{rel} {name}")
            else:
                z.writestr(str(rel), data)
        if not {"release", "lib/modules", "lib/jvm.cfg", "lib/security/cacerts"}.issubset(z.namelist()):
            raise ValueError("运行包不完整")
    if "lib/server/libjvm.so libjvm.so" not in links or "bin/java libmdjava.so" not in links:
        raise ValueError("运行包缺少 JVM")
    (assets / "links.txt").write_text("\n".join(sorted(links)), encoding="ascii")
    (assets / "source.txt").write_text(
        RELEASE + ARCHIVE + "\nSHA-256 " + DIGEST + "\n"
        "https://github.com/openjdk/jdk21u/tree/ccb06ed8ec75\n"
        "https://github.com/Project-crafting/openjdk-android-hostcraft/tree/openjdk-2026.11.01-0456\n",
        encoding="ascii",
    )
    notices = assets / "notices"
    notices.mkdir(exist_ok=True)
    for name in ("LICENSE", "ASSEMBLY_EXCEPTION", "ADDITIONAL_LICENSE_INFO"):
        shutil.copyfile(ROOT / "tool" / "openjdk" / name, notices / name)
    for name in ("NOTICE", "NOTICE.toolchain"):
        shutil.copyfile(ndk / name, notices / name)
    cxx = next(ndk.glob("toolchains/llvm/prebuilt/*/sysroot/usr/lib/aarch64-linux-android/libc++_shared.so"))
    shutil.copyfile(cxx, native / cxx.name)
    with tempfile.TemporaryDirectory() as temp:
        src = ROOT / "tool" / "HostProbe.java"
        # 与 Android 构建共用 JDK 17，自检程序仍要求手机内置运行时的主版本为 21。
        subprocess.run(["javac", "--release", "17", "-encoding", "UTF-8", "-d", temp, str(src)], check=True)
        subprocess.run(["jar", "--create", "--file", str(assets / "probe.jar"), "-C", temp, "."], check=True)
    print(f"Java 21 / {ABI} · {len(links)} mappings · {assets / 'runtime.zip'}")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--archive", type=Path)
    parser.add_argument("--ndk", type=Path)
    args = parser.parse_args()
    ndk = args.ndk or Path(os.environ["ANDROID_HOME"]) / "ndk" / "28.2.13676358"
    assemble(args.archive, ndk)


if __name__ == "__main__":
    main()
