using Xunit;

namespace Commandem.Windows.Tests;

public sealed class CredentialLockerTests
{
    [Fact]
    public void NativeLockerRoundTripAndDeletionUseOnlyAnOwnedSyntheticEntry()
    {
        var vault = new Locker();
        string resource = "Commandem.Windows.Tests/" + Guid.NewGuid().ToString("N");
        try
        {
            Assert.Null(vault.Read(resource));
            vault.Save(resource, "synthetic-local-device-credential");
            Assert.Equal("synthetic-local-device-credential", vault.Read(resource));
            vault.Save(resource, "replacement-synthetic-credential");
            Assert.Equal("replacement-synthetic-credential", vault.Read(resource));
            vault.Delete(resource);
            Assert.Null(vault.Read(resource));
        }
        finally { vault.Delete(resource); }
    }
}
