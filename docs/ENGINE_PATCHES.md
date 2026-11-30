# goshs Engine Patches

LumaShare uses the tagged upstream release `goshs v2.1.8` as its protocol engine
for WebDAV, FTP and SMB. The source under `third_party/goshs` is kept in the
project so the shipped binary can be rebuilt without downloading a modified
binary.

## 1. SMB directory listing layout

`smbserver/server.go` builds `FILE_NAMES_INFORMATION` entries for
`QUERY_DIRECTORY`. The original layout did not match the SMB2 wire structure
expected by common clients, which caused directory enumeration to fail even
after a successful SMB session and tree connect.

The response now writes:

- `NextEntryOffset`
- `FileIndex`
- `CreationTime`
- `LastAccessTime`
- `LastWriteTime`
- `ChangeTime`
- `EndOfFile`
- `AllocationSize`
- `FileAttributes`
- UTF-16LE file name

## 2. Windows SMB rename

Upstream renames a file while the Go `*os.File` handle is still open. Go's
Windows file open path does not include `FILE_SHARE_DELETE`, so
`MoveFileExW`/`os.Rename` can fail with `STATUS_ACCESS_DENIED`.

The engine now closes the current file handle immediately before the rename,
performs the rename, and reopens the renamed path when needed. This preserves
subsequent SMB operations and makes rename work on Windows.

## 3. Login hash logging removed

Upstream goshs is also an offensive-security tool and logs captured NTLM
hashes and hashcat input after SMB authentication. That behavior is not
appropriate for a normal file-sharing service.

In this build:

- login hashes are never written to the log;
- automatic hash cracking is not invoked;
- hashcat input is not emitted;
- only accepted/rejected login events are logged, without credentials.

The SMB password is still verified with the upstream NTLMv1/NTLMv2 verifier.

## 4. TUI compatibility stub

`tui/generator_compat.go` replaces an upstream-generated TUI payload table that
is unrelated to file serving. The local build intentionally contains no
reverse-shell command templates.

## 5. Container FTP passive mode

`ftpserver/ftpserver.go` reads two optional environment variables:

- `LUMASHARE_FTP_PUBLIC_IP`: the IPv4 address advertised in passive-mode
  responses.
- `LUMASHARE_FTP_PASSIVE_PORTS`: a fixed range such as `30000-30009`.

This lets Docker publish a small, deterministic passive data-port range while
the client still receives the host's LAN address rather than the container's
private bridge address.

## 6. NTLM always-sign negotiation

Every NTLM challenge now advertises `NTLMSSP_NEGOTIATE_ALWAYS_SIGN` (`0x00008000`).
Linux SMB clients using SPNEGO require this flag to generate the mechanism-list
MIC; without it authentication fails with `Signing without integrity` even though
the share is otherwise reachable.

Two related fixes were needed:

- The upstream constant table labelled `0x00000010` as `ALWAYS_SIGN`. That bit is
  actually `NTLMSSP_NEGOTIATE_SIGN`; the real `ALWAYS_SIGN` bit is `0x00008000`.
- Upstream starts its NTLM-downgrade ratchet at `DowngradeNTLMv1`, so the
  challenge sent to a fresh client was the deliberately weakened variant. As a
  normal file service rather than a credential-capture tool, LumaShare now
  defaults to `DowngradeNTLMv2` (full flags, no downgrade).

## Rebuild

On Windows, run the project build script:

```powershell
powershell -ExecutionPolicy Bypass -File .\build.ps1
```

On Linux or macOS:

```bash
mkdir -p bin
(cd third_party/goshs && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ../../bin/goshs .)
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o lumashare .
```

The resulting manager binary includes the embedded web interface, and the
engine binary is loaded from `bin/`.
