# 常驻助手：标准输入一行一条 JSON 命令，标准输出回一行 JSON。按键和鼠标都走 SendInput，和真人按的一样先到系统再到窗口。
$ErrorActionPreference = 'Stop'
$enc = New-Object Text.UTF8Encoding $false
[Console]::InputEncoding = $enc; [Console]::OutputEncoding = $enc
Add-Type -AssemblyName System.Drawing
Add-Type -TypeDefinition @'
using System; using System.Collections.Generic; using System.Runtime.InteropServices; using System.Text; using System.Threading;
public static class W {
  [StructLayout(LayoutKind.Sequential)] public struct RECT { public int L, T, R, B; }
  [StructLayout(LayoutKind.Sequential)] public struct POINT { public int X, Y; }
  [StructLayout(LayoutKind.Sequential)] public struct MOUSEINPUT { public int dx, dy; public uint mouseData, dwFlags, time; public IntPtr extra; }
  [StructLayout(LayoutKind.Sequential)] public struct KEYBDINPUT { public ushort wVk, wScan; public uint dwFlags, time; public IntPtr extra; }
  [StructLayout(LayoutKind.Explicit)] public struct U { [FieldOffset(0)] public MOUSEINPUT mi; [FieldOffset(0)] public KEYBDINPUT ki; }
  [StructLayout(LayoutKind.Sequential)] public struct INPUT { public uint type; public U u; }
  delegate bool EnumProc(IntPtr h, IntPtr l);
  [DllImport("user32.dll", SetLastError = true)] static extern uint SendInput(uint n, INPUT[] p, int cb);
  [DllImport("user32.dll")] static extern bool EnumWindows(EnumProc cb, IntPtr l);
  [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
  [DllImport("user32.dll")] static extern bool IsIconic(IntPtr h);
  [DllImport("user32.dll")] static extern bool IsZoomed(IntPtr h);
  [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetWindowText(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetClassName(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll")] static extern bool GetWindowRect(IntPtr h, out RECT r);
  [DllImport("user32.dll")] static extern bool ClientToScreen(IntPtr h, ref POINT p);
  [DllImport("user32.dll")] static extern IntPtr GetForegroundWindow();
  [DllImport("user32.dll")] static extern bool SetForegroundWindow(IntPtr h);
  [DllImport("user32.dll")] static extern bool ShowWindow(IntPtr h, int c);
  [DllImport("user32.dll")] static extern bool PostMessage(IntPtr h, uint m, IntPtr w, IntPtr l);
  [DllImport("user32.dll")] static extern bool SetCursorPos(int x, int y);
  [DllImport("user32.dll")] static extern uint MapVirtualKey(uint c, uint t);
  [DllImport("user32.dll")] public static extern int GetSystemMetrics(int i);
  static string Text(IntPtr h, bool cls) { var s = new StringBuilder(300); if (cls) GetClassName(h, s, 300); else GetWindowText(h, s, 300); return s.ToString().Replace("|", "/"); }
  public static string[] Windows() {
    var list = new List<string>(); IntPtr fg = GetForegroundWindow();
    EnumWindows((h, l) => { if (IsWindowVisible(h)) { uint pid; GetWindowThreadProcessId(h, out pid); RECT r; GetWindowRect(h, out r); POINT p = new POINT(); ClientToScreen(h, ref p);
      if (r.R - r.L > 1 && r.B - r.T > 1) list.Add(string.Join("|", h.ToInt64(), pid, Text(h, true), Text(h, false), r.L, r.T, r.R, r.B, p.X, p.Y, IsIconic(h) ? 1 : 0, IsZoomed(h) ? 1 : 0, h == fg ? 1 : 0)); } return true; }, IntPtr.Zero);
    return list.ToArray();
  }
  static bool Ext(int vk) { return (vk >= 0x21 && vk <= 0x28) || vk == 0x2D || vk == 0x2E || vk == 0x5B; }
  static INPUT K(int vk, bool up) { var i = new INPUT(); i.type = 1; i.u.ki.wVk = (ushort)vk; i.u.ki.wScan = (ushort)MapVirtualKey((uint)vk, 0); i.u.ki.dwFlags = (up ? 2u : 0u) | (Ext(vk) ? 1u : 0u); return i; }
  static void Send(INPUT i) { if (SendInput(1, new[] { i }, Marshal.SizeOf(typeof(INPUT))) != 1) throw new Exception("SendInput failed " + Marshal.GetLastWin32Error()); }
  public static void Key(int vk, bool ctrl, bool shift, bool alt) {
    if (ctrl) Send(K(0x11, false)); if (shift) Send(K(0x10, false)); if (alt) Send(K(0x12, false)); Thread.Sleep(25);
    Send(K(vk, false)); Thread.Sleep(40); Send(K(vk, true)); Thread.Sleep(25);
    if (alt) Send(K(0x12, true)); if (shift) Send(K(0x10, true)); if (ctrl) Send(K(0x11, true));
  }
  static void M(uint f) { var i = new INPUT(); i.type = 0; i.u.mi.dwFlags = f; Send(i); }
  public static void Click(int x, int y, int n) { SetCursorPos(x, y); Thread.Sleep(120); for (int k = 0; k < n; k++) { M(2); Thread.Sleep(40); M(4); Thread.Sleep(90); } }
  public static void Drag(int x1, int y1, int x2, int y2) {
    SetCursorPos(x1, y1); Thread.Sleep(120); M(2); Thread.Sleep(250);
    for (int k = 1; k <= 12; k++) { SetCursorPos(x1 + (x2 - x1) * k / 12, y1 + (y2 - y1) * k / 12); var i = new INPUT(); i.type = 0; i.u.mi.dwFlags = 1; i.u.mi.dx = 0; Send(i); Thread.Sleep(30); }
    Thread.Sleep(150); M(4);
  }
  [DllImport("user32.dll")] static extern bool SystemParametersInfo(uint a, uint b, IntPtr p, uint f);
  [DllImport("user32.dll")] static extern bool AttachThreadInput(uint a, uint b, bool on);
  [DllImport("kernel32.dll")] static extern uint GetCurrentThreadId();
  // 不用「先按一下 Alt」的老办法：那会让程序进系统菜单状态，吃掉后面的按键
  public static bool Front(IntPtr h) {
    if (GetForegroundWindow() == h) return true;
    SystemParametersInfo(0x2001, 0, IntPtr.Zero, 0); SetForegroundWindow(h); Thread.Sleep(80);
    if (GetForegroundWindow() == h) return true;
    uint pid; uint other = GetWindowThreadProcessId(GetForegroundWindow(), out pid), me = GetCurrentThreadId();
    AttachThreadInput(me, other, true); SetForegroundWindow(h); AttachThreadInput(me, other, false); Thread.Sleep(80);
    return GetForegroundWindow() == h;
  }
  [DllImport("user32.dll")] static extern bool SetWindowPos(IntPtr h, IntPtr a, int x, int y, int w, int hh, uint f);
  public static void Move(IntPtr h, int x, int y, int w, int hh) { SetWindowPos(h, IntPtr.Zero, x, y, w, hh, w == 0 ? 0x15u : 0x14u); }
  public static void Show(IntPtr h, int c) { ShowWindow(h, c); }
  [StructLayout(LayoutKind.Sequential)] struct GTI { public int cb; public uint flags; public IntPtr active, focus, capture, menu, move, caret; public RECT rc; }
  [DllImport("user32.dll")] static extern bool GetGUIThreadInfo(uint t, ref GTI g);
  public static string Focus() { var g = new GTI(); g.cb = Marshal.SizeOf(typeof(GTI)); if (!GetGUIThreadInfo(0, ref g)) return "?"; return (g.focus == IntPtr.Zero ? "无" : Text(g.focus, true)) + (g.menu != IntPtr.Zero ? "（菜单中）" : ""); }
  public static void AltTab() { Send(K(0x12, false)); Thread.Sleep(60); Send(K(0x09, false)); Thread.Sleep(40); Send(K(0x09, true)); Thread.Sleep(500); Send(K(0x12, true)); }
  [DllImport("user32.dll", EntryPoint = "SystemParametersInfoW")] static extern bool SpiGet(uint a, uint b, ref int v, uint f);
  // 系统的「动画效果」：Windows Server 默认关着，页面会当成减少动态。返回原来的值，再打开
  public static int Animate() { int was = 0; SpiGet(0x1042, 0, ref was, 0); SystemParametersInfo(0x1043, 0, new IntPtr(1), 3); return was; }
  public static void Close(IntPtr h) { PostMessage(h, 0x10, IntPtr.Zero, IntPtr.Zero); }
}
'@
function Grab([int]$l, [int]$t, [int]$w, [int]$h) {
  $b = [Drawing.Bitmap]::new($w, $h, [Drawing.Imaging.PixelFormat]::Format32bppRgb)
  $g = [Drawing.Graphics]::FromImage($b); $g.CopyFromScreen($l, $t, 0, 0, $b.Size); $g.Dispose(); $b
}
[Console]::Out.WriteLine('{"ready":true}')
while ($null -ne ($line = [Console]::In.ReadLine())) {
  try {
    $c = $line | ConvertFrom-Json; $r = $true
    switch ($c.op) {
      'windows' { $r = @([W]::Windows()) }
      'key' { [W]::Key([int]$c.vk, [bool]$c.ctrl, [bool]$c.shift, [bool]$c.alt) }
      'click' { [W]::Click([int]$c.x, [int]$c.y, [int]$c.n) }
      'drag' { [W]::Drag([int]$c.x1, [int]$c.y1, [int]$c.x2, [int]$c.y2) }
      'front' { $r = [W]::Front([IntPtr][long]$c.h) }
      'move' { [W]::Move([IntPtr][long]$c.h, [int]$c.x, [int]$c.y, [int]$c.w, [int]$c.hh) }
      'show' { [W]::Show([IntPtr][long]$c.h, [int]$c.c) }
      'close' { [W]::Close([IntPtr][long]$c.h) }
      'animate' { $r = [W]::Animate() }
      'focus' { $r = [W]::Focus() }
      'alttab' { [W]::AltTab() }
      'screen' { $r = @([W]::GetSystemMetrics(0), [W]::GetSystemMetrics(1)) }
      'shot' { $b = Grab 0 0 ([W]::GetSystemMetrics(0)) ([W]::GetSystemMetrics(1)); $b.Save($c.file, [Drawing.Imaging.ImageFormat]::Png); $b.Dispose() }
      'hash' {
        $b = Grab $c.l $c.t $c.w $c.h
        $d = $b.LockBits([Drawing.Rectangle]::new(0, 0, $b.Width, $b.Height), 'ReadOnly', 'Format32bppRgb')
        $buf = [byte[]]::new($d.Stride * $b.Height); [Runtime.InteropServices.Marshal]::Copy($d.Scan0, $buf, 0, $buf.Length); $b.UnlockBits($d); $b.Dispose()
        $r = [BitConverter]::ToString([Security.Cryptography.SHA1]::HashData($buf)).Replace('-', '')
      }
      default { throw "unknown op $($c.op)" }
    }
    $o = @{ ok = $true; r = $r }
  } catch { $o = @{ ok = $false; e = "$_" } }
  [Console]::Out.WriteLine(($o | ConvertTo-Json -Compress -Depth 4))
}
