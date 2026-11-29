# Dismiss-modal watcher for the ORIGINAL side: the legacy app surfaces Debug.LogError as a
# MODAL MessageBox (title "Error") that blocks its UI thread — e.g. when the shared
# Registry.xml holds a non-FILETIME LastUpdateCheckDate (a defect GConverter itself wrote;
# see docs/PERF_AB_REPORT.md). This loop closes any visible top-level window titled "Error"
# owned by -TargetPid every 250ms until -StopFile appears. It never touches the main window.
param(
    [int]$TargetPid = 0,
    [string]$StopFile = "",
    [int]$MaxSeconds = 1800
)
Add-Type @"
using System;
using System.Text;
using System.Runtime.InteropServices;
public class Dismiss {
    delegate bool EnumProc(IntPtr hWnd, IntPtr lParam);
    [DllImport("user32.dll")] static extern bool EnumWindows(EnumProc cb, IntPtr l);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int GetWindowTextW(IntPtr h, StringBuilder s, int m);
    [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
    [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
    [DllImport("user32.dll")] static extern IntPtr SendMessageW(IntPtr h, uint msg, IntPtr w, IntPtr l);
    public static int Close(string title, uint target) {
        int closed = 0;
        EnumWindows((h, l) => {
            uint pid; GetWindowThreadProcessId(h, out pid);
            if (pid == target && IsWindowVisible(h)) {
                var sb = new StringBuilder(512); GetWindowTextW(h, sb, 512);
                if (sb.ToString() == title) {
                    SendMessageW(h, 0x0100 /*WM_KEYDOWN*/, (IntPtr)0x0D, IntPtr.Zero);
                    SendMessageW(h, 0x0101 /*WM_KEYUP*/,   (IntPtr)0x0D, IntPtr.Zero);
                    SendMessageW(h, 0x0110 /*WM_CLOSE*/,   IntPtr.Zero, IntPtr.Zero);
                    closed++;
                }
            }
            return true;
        }, IntPtr.Zero);
        return closed;
    }
}
"@
$deadline = (Get-Date).AddSeconds($MaxSeconds)
while ($true) {
    if ($TargetPid -gt 0) { [void][Dismiss]::Close("Error", [uint32]$TargetPid) }
    if ($StopFile -and (Test-Path $StopFile)) { break }
    if ((Get-Date) -gt $deadline) { break }
    Start-Sleep -Milliseconds 250
}
