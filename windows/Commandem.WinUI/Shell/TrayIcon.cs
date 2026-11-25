using System.Runtime.InteropServices;

namespace Commandem.Windows;

internal sealed class TrayIcon : IDisposable
{
    private const uint TrayMessage = 0x8001;
    private const uint LeftUp = 0x0202;
    private const uint RightUp = 0x0205;
    private readonly nint window;
    private readonly Subclass callback;
    private readonly uint explorerRestart = RegisterWindowMessage("TaskbarCreated");
    private readonly Action open;
    private readonly Action quit;
    private bool attached;

    public TrayIcon(nint window, Action open, Action quit)
    {
        this.window = window;
        this.open = open;
        this.quit = quit;
        callback = OnMessage;
        if (!SetWindowSubclass(window, callback, 1, 0)) return;
        attached = AddIcon();
        if (!attached) RemoveWindowSubclass(window, callback, 1);
    }

    public bool Available => attached;

    private IconData Data() => new()
    {
        Size = (uint)Marshal.SizeOf<IconData>(),
        Window = window,
        Id = 1,
        Flags = 7,
        Callback = TrayMessage,
        Icon = LoadIcon(0, (nint)32512),
        Tip = "Commandem",
        Info = "",
        Title = "",
    };

    private bool AddIcon()
    {
        var data = Data();
        return Shell_NotifyIcon(0, ref data);
    }

    private nint OnMessage(nint handle, uint message, nuint wParam, nint lParam, nuint id, nuint data)
    {
        if (message == explorerRestart) AddIcon();
        if (message == TrayMessage)
        {
            if (lParam == LeftUp) open();
            if (lParam == RightUp) ShowMenu();
            return 0;
        }
        return DefSubclassProc(handle, message, wParam, lParam);
    }

    private void ShowMenu()
    {
        nint menu = CreatePopupMenu();
        if (menu == 0) return;
        uint choice;
        try
        {
            AppendMenu(menu, 0, 1, "Open Commandem");
            AppendMenu(menu, 0, 2, "Quit Commandem");
            if (!GetCursorPos(out var point)) return;
            SetForegroundWindow(window);
            choice = TrackPopupMenu(menu, 0x0102, point.X, point.Y, 0, window, 0);
            PostMessage(window, 0, 0, 0);
        }
        finally { DestroyMenu(menu); }
        if (choice == 1) open();
        if (choice == 2) quit();
    }

    public void Dispose()
    {
        if (!attached) return;
        attached = false;
        var data = Data();
        Shell_NotifyIcon(2, ref data);
        RemoveWindowSubclass(window, callback, 1);
    }

    [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
    private struct IconData
    {
        public uint Size;
        public nint Window;
        public uint Id, Flags, Callback;
        public nint Icon;
        [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 128)] public string Tip;
        public uint State, StateMask;
        [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 256)] public string Info;
        public uint Version;
        [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 64)] public string Title;
        public uint InfoFlags;
        public Guid Guid;
        public nint BalloonIcon;
    }

    [StructLayout(LayoutKind.Sequential)]
    private struct Point { public int X, Y; }

    private delegate nint Subclass(nint window, uint message, nuint wParam, nint lParam, nuint id, nuint data);
    [DllImport("comctl32")] private static extern bool SetWindowSubclass(nint window, Subclass callback, nuint id, nuint data);
    [DllImport("comctl32")] private static extern bool RemoveWindowSubclass(nint window, Subclass callback, nuint id);
    [DllImport("comctl32")] private static extern nint DefSubclassProc(nint window, uint message, nuint wParam, nint lParam);
    [DllImport("shell32", CharSet = CharSet.Unicode)] private static extern bool Shell_NotifyIcon(uint message, ref IconData data);
    [DllImport("user32", CharSet = CharSet.Unicode)] private static extern nint LoadIcon(nint module, nint name);
    [DllImport("user32", CharSet = CharSet.Unicode)] private static extern uint RegisterWindowMessage(string name);
    [DllImport("user32")] private static extern nint CreatePopupMenu();
    [DllImport("user32", CharSet = CharSet.Unicode)] private static extern bool AppendMenu(nint menu, uint flags, nuint id, string text);
    [DllImport("user32")] private static extern bool DestroyMenu(nint menu);
    [DllImport("user32")] private static extern bool GetCursorPos(out Point point);
    [DllImport("user32")] internal static extern bool IsWindowVisible(nint window);
    [DllImport("user32")] internal static extern nint GetForegroundWindow();
    [DllImport("user32")] internal static extern bool SetForegroundWindow(nint window);
    [DllImport("user32")] private static extern uint TrackPopupMenu(nint menu, uint flags, int x, int y, int reserved, nint owner, nint bounds);
    [DllImport("user32", CharSet = CharSet.Unicode)] private static extern bool PostMessage(nint window, uint message, nuint wParam, nint lParam);
}
