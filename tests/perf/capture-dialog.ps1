param([int]$TargetPid = 0, [string]$Title = "Error")
Add-Type @"
using System;
using System.Text;
using System.Collections.Generic;
using System.Runtime.InteropServices;
public class WinCap {
    delegate bool EnumProc(IntPtr hWnd, IntPtr lParam);
    [DllImport("user32.dll")] static extern bool EnumWindows(EnumProc cb, IntPtr l);
    [DllImport("user32.dll")] static extern bool EnumChildWindows(IntPtr parent, EnumProc cb, IntPtr l);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int GetWindowTextW(IntPtr h, StringBuilder s, int m);
    [DllImport("user32.dll")] static extern int GetWindowTextLengthW(IntPtr h);
    [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
    [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
    public static List<string> Dump(uint target) {
        var found = new List<string>();
        EnumWindows((h, l) => {
            uint pid; GetWindowThreadProcessId(h, out pid);
            if (pid == target && IsWindowVisible(h)) {
                var sb = new StringBuilder(1024); GetWindowTextW(h, sb, 1024);
                found.Add("TOP|" + sb);
                EnumChildWindows(h, (c, cl) => {
                    var cs = new StringBuilder(4096); GetWindowTextW(c, cs, 4096);
                    if (cs.Length > 0) found.Add("CHILD|" + cs);
                    return true;
                }, IntPtr.Zero);
            }
            return true;
        }, IntPtr.Zero);
        return found;
    }
}
"@
if ($TargetPid -gt 0) {
    [WinCap]::Dump([uint32]$TargetPid) | ForEach-Object { Write-Output $_ }
} else {
    Get-Process -Name FileConverter -ErrorAction SilentlyContinue | ForEach-Object {
        Write-Output ("PID=" + $_.Id)
        [WinCap]::Dump([uint32]$_.Id) | ForEach-Object { Write-Output $_ }
    }
}
