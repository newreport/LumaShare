# Third-Party Notices

LumaShare includes and links the following third-party software.

## goshs v2.1.8

- Project: <https://github.com/patrickhener/goshs>
- Local source: `third_party\goshs`
- License: MIT
- Local build: `bin\goshs.exe`

The local source contains small compatibility and security patches documented in
`docs\ENGINE_PATCHES.md`.

```text
MIT License

Copyright (c) 2026 Patrick Hener

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## Go standard library

The application and protocol engine are compiled with Go. The Go standard
library is distributed under the BSD 3-Clause license. See the Go source tree
under `.tools\go\go\LICENSE` for the full text.

## Go modules

goshs is built with open-source Go modules listed in
`third_party\goshs\go.mod` and `third_party\goshs\go.sum`. Their license files
are retained in the local module cache under `.tools\gomodcache`.

## Python test dependencies

The SMB smoke test uses `smbprotocol`, `smbclient`, `pyspnego`, `cryptography`,
`cffi`, `pycparser` and `sspilib`, installed locally under `.tools\pydeps`.
These packages are development-only and are not required to run LumaShare.
