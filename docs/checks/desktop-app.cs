// MobiumDesk for Windows: the app desktop.sh drives there, with what
// desktop-app.swift has. A login (mobium / hunter2), a counter with a context
// menu, a file to open with a double click and to drag into a tray, a tip
// shown on hover, a dialog, a 40-row list and a menu command. desktop.sh
// builds it with the C# 5 compiler that ships with Windows.
using System;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Input;
using System.Windows.Media;

public class MobiumDesk : Window {
    int count, opened, dropped;
    Point pressed;
    readonly TextBlock counter = Say("count", "Count: 0");

    static T Id<T>(T e, string id) where T : DependencyObject {
        AutomationProperties.SetAutomationId(e, id);
        return e;
    }

    static TextBlock Say(string id, string text) {
        return Id(new TextBlock { Text = text, Padding = new Thickness(6), Margin = new Thickness(0, 0, 10, 0),
            VerticalAlignment = VerticalAlignment.Center }, id);
    }

    static Button Press(string id, string text, Action act) {
        var b = Id(new Button { Content = text, Padding = new Thickness(10, 4, 10, 4), Margin = new Thickness(0, 5, 10, 5),
            HorizontalAlignment = HorizontalAlignment.Left }, id);
        b.Click += delegate { act(); };
        return b;
    }

    static StackPanel Row(params UIElement[] es) {
        var p = new StackPanel { Orientation = Orientation.Horizontal };
        foreach (var e in es) p.Children.Add(e);
        return p;
    }

    static MenuItem Item(string id, string text, Action act) {
        var m = Id(new MenuItem { Header = text }, id);
        m.Click += delegate { act(); };
        return m;
    }

    void Count(int n) { count = n; counter.Text = "Count: " + n; }

    MobiumDesk() {
        Title = "MobiumDesk";
        Width = 640;
        Height = 620;
        WindowStartupLocation = WindowStartupLocation.CenterScreen;

        var reset = Item("reset", "Reset Counter", delegate { Count(0); });
        reset.InputGestureText = "Ctrl+Shift+R";
        var probe = new MenuItem { Header = "Probe" };
        probe.Items.Add(reset);
        var bar = new Menu();
        bar.Items.Add(probe);
        var cmd = new RoutedCommand();
        cmd.InputGestures.Add(new KeyGesture(Key.R, ModifierKeys.Control | ModifierKeys.Shift));
        CommandBindings.Add(new CommandBinding(cmd, delegate { Count(0); }));

        var user = Id(new TextBox { Margin = new Thickness(0, 5, 0, 5) }, "username");
        AutomationProperties.SetName(user, "Username");
        var pass = Id(new PasswordBox { Margin = new Thickness(0, 5, 0, 5) }, "password");
        AutomationProperties.SetName(pass, "Password");
        var status = Say("status", "Signed out");
        var signIn = Press("signin", "Sign In", delegate {
            status.Text = user.Text == "mobium" && pass.Password == "hunter2"
                ? "Signed in as " + user.Text : "Wrong username or password";
        });

        var increment = Press("increment", "Increment", delegate { Count(count + 1); });
        increment.ContextMenu = new ContextMenu();
        increment.ContextMenu.Items.Add(Item("add-ten", "Add Ten", delegate { Count(count + 10); }));

        var openedText = Say("opened", "Opened: 0");
        var droppedText = Say("dropped", "Dropped: 0");
        var file = Say("file", "Notes.txt");
        file.Background = Brushes.LightBlue;
        file.MouseLeftButtonDown += delegate(object s, MouseButtonEventArgs e) {
            pressed = e.GetPosition(this);
            if (e.ClickCount == 2) openedText.Text = "Opened: " + ++opened;
        };
        file.MouseMove += delegate(object s, MouseEventArgs e) {
            var by = e.GetPosition(this) - pressed;
            if (e.LeftButton == MouseButtonState.Pressed
                && (Math.Abs(by.X) >= SystemParameters.MinimumHorizontalDragDistance
                    || Math.Abs(by.Y) >= SystemParameters.MinimumVerticalDragDistance))
                DragDrop.DoDragDrop(file, "Notes.txt", DragDropEffects.Copy);
        };
        var tray = Say("tray", "Tray");
        tray.Width = 110;
        tray.Background = Brushes.LightGreen;
        tray.AllowDrop = true;
        tray.Drop += delegate { droppedText.Text = "Dropped: " + ++dropped; };
        var tip = Say("tip", "Drag the file into the tray");
        tip.Visibility = Visibility.Collapsed;
        var help = Say("help", "Help");
        help.Background = Brushes.Transparent;
        help.MouseEnter += delegate { tip.Visibility = Visibility.Visible; };
        help.MouseLeave += delegate { tip.Visibility = Visibility.Collapsed; };

        var rows = Id(new ListBox(), "rows");
        for (var i = 1; i <= 40; i++) rows.Items.Add("Row " + i);

        var top = new StackPanel { Margin = new Thickness(14) };
        foreach (var e in new UIElement[] { user, pass, signIn, status, Press("show-sheet", "Show Sheet", Sheet),
            Row(increment, counter), Row(file, tray, openedText, droppedText, help, tip) })
            top.Children.Add(e);
        var all = new DockPanel();
        DockPanel.SetDock(bar, Dock.Top);
        DockPanel.SetDock(top, Dock.Top);
        all.Children.Add(bar);
        all.Children.Add(top);
        all.Children.Add(rows);
        Content = all;
    }

    void Sheet() {
        var w = new Window { Title = "A sheet", Owner = this, SizeToContent = SizeToContent.WidthAndHeight,
            WindowStartupLocation = WindowStartupLocation.CenterOwner, ShowInTaskbar = false };
        var p = new StackPanel { Margin = new Thickness(40) };
        p.Children.Add(Say("sheet-title", "A sheet"));
        p.Children.Add(Press("dismiss", "Dismiss", w.Close));
        w.Content = p;
        w.ShowDialog();
    }

    [STAThread]
    public static void Main() { new Application().Run(new MobiumDesk()); }
}
