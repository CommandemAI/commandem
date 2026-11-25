using Microsoft.UI.Xaml;

namespace Commandem.Windows;

public partial class App : Application
{
    private MainWindow? window;
    public App() => InitializeComponent();

    protected override async void OnLaunched(LaunchActivatedEventArgs args)
    {
        window = new MainWindow();
        await window.StartShellAsync();
    }
}
