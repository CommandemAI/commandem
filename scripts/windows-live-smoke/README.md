# Windows live smoke

This opt-in check runs the real Windows client against a disposable HTTPS
backend on the Mac. It uses the A1 fake Claude and does not run a provider or
mutate the installed Commandem state. Use the VM serialization and Git bundle
transfer procedure in [windows/README.md](../../windows/README.md).

Build the Mac CLI and fake from the same checkout into a private directory.

```sh
go build -o "$smoke_dir/commandem" ./cmd/commandem
go build -o "$smoke_dir/fakeclaude" ./internal/harnesstest/fakeclaude
```

On the VM, build the console project explicitly. The normal validation script
does not build or run this project.

```powershell
dotnet build windows/Commandem.LiveSmoke/Commandem.LiveSmoke.csproj -c Debug -r win-arm64 -maxcpucount:2
```

On the Mac, give the runner the dedicated VM bridge, its Mac and guest IPv4
addresses, the existing SSH host alias, and the absolute path to the console
DLL on the guest.

```sh
python3 scripts/windows-live-smoke/run.py \
  --interface bridge101 --bind "$mac_bridge_ip" --guest "$vm_ip" \
  --ssh-host commandem-winvm --guest-dll "$guest_dll" \
  --commandem "$smoke_dir/commandem" --fake "$smoke_dir/fakeclaude" \
  --receipt "$smoke_dir/live.json"
```

The first phase expects an approval and checks that the hello fixture fails
specifically because no confirmation arrives. The positive phases check pinned
pairing and Credential Locker, transcript reload, Allow once, Deny, and a
stream cancellation that reaps the exact fake process within five seconds.
The final controls check that a read-scoped client sends zero mutation
requests and that the server rejects a mutation with dispatch disabled.
The receipt contains no pairing codes or bearer tokens. The console does
not exercise the WinUI action controls.
