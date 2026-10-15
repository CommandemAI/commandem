using Commandem.Windows.Client;
using Windows.Security.Credentials;

namespace Commandem.Windows;

public sealed class Locker : ITokenVault
{
    private const string User = "paired-device";
    private readonly PasswordVault vault = new();
    public void Save(string resource, string token) => vault.Add(new PasswordCredential(resource, User, token));
    public string? Read(string resource)
    {
        try
        {
            var credential = vault.Retrieve(resource, User);
            credential.RetrievePassword();
            return credential.Password;
        }
        catch (Exception error) when (error.HResult == unchecked((int)0x80070490)) { return null; }
    }
    public void Delete(string resource)
    {
        try { vault.Remove(vault.Retrieve(resource, User)); }
        catch (Exception error) when (error.HResult == unchecked((int)0x80070490)) { }
    }
}
