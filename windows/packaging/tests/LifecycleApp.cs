// Built only in the disposable lifecycle test checkout.
using System.Security.Cryptography;
using System.Text;
using System.Text.Json;
using Commandem.Windows.Client;
using Microsoft.UI.Xaml;

namespace Commandem.Windows;

public partial class App : Application
{
    public App() => InitializeComponent();

    protected override void OnLaunched(LaunchActivatedEventArgs args)
    {
        const string root = @"__FIXTURE_ROOT__";
        var result = new Dictionary<string, object>();
        try
        {
            string run = Path.GetFileName(root);
            string mode = File.ReadAllText(Path.Combine(root, "mode")).Trim();
            string path = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                "Commandem", run + ".json");
            var vault = new Locker();
            var store = new ConnectionStore(path, mode == "wrong-resource" ? new WrongResourceVault(vault) : vault);
            var server = new Uri("https://" + run.ToLowerInvariant() + ".invalid/");
            const string token = "synthetic-a8-never-sent";
            var expected = new Connection(server.AbsoluteUri, token);
            string resource = "Commandem.Windows/" + Convert.ToHexString(SHA256.HashData(Encoding.UTF8.GetBytes(server.AbsoluteUri)));
            if (mode == "seed") store.Save(expected);
            if (mode == "clear")
            {
                store.Forget();
                vault.Delete(resource);
            }
            var saved = store.Load();
            var identity = global::Windows.ApplicationModel.Package.Current.Id;
            var version = identity.Version;
            result["family"] = identity.FamilyName;
            result["version"] = $"{version.Major}.{version.Minor}.{version.Build}.{version.Revision}";
            result["mode"] = mode;
            result["settingsPresent"] = File.Exists(path);
            result["settingsMatch"] = saved?.Server == expected.Server && saved.AllowHttp == expected.AllowHttp && saved.Pin == expected.Pin;
            result["tokenMatches"] = saved?.Token == token;
            result["lockerPresent"] = vault.Read(resource) == token;
            result["tokenInSettings"] = File.Exists(path) && File.ReadAllText(path).Contains(token, StringComparison.Ordinal);
        }
        catch (Exception error)
        {
            result["error"] = error.GetType().Name;
            result["hresult"] = error.HResult.ToString("X8");
        }
        File.WriteAllText(Path.Combine(root, "receipt.tmp"), JsonSerializer.Serialize(result));
        File.Move(Path.Combine(root, "receipt.tmp"), Path.Combine(root, "receipt.json"), true);
        Exit();
    }
    private sealed class WrongResourceVault(ITokenVault actual) : ITokenVault
    {
        public string? Read(string resource) => actual.Read(resource + "/negative-control");
        public void Save(string resource, string token) => throw new InvalidOperationException();
        public void Delete(string resource) => throw new InvalidOperationException();
    }
}
