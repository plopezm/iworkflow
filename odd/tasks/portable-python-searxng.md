# Portable Python for the managed SearXNG

The managed SearXNG must install on a machine with no usable Python. Existing design: `odd/tasks/embedded-searxng.md`.

## Specs

- **S1** User request: "Alguna mejora que podamos aplicar a Sear para que no dependa de Python esté instalado?". A system Python (3.10 or newer, able to create a venv) stays the first option. A portable Python is the fallback when no candidate is found, all are too old, or venv creation with the system one fails.
- **S2** The portable Python is a pinned `python-build-standalone` release with one pinned SHA-256 per platform: Linux x86_64 and aarch64 (glibc), macOS x86_64 and arm64, Windows x86_64. A checksum mismatch fails the install and leaves no usable installation. Download and unpacked size are bounded; no archive entry or link may escape the destination.
- **S3** Everything lives under `<IWF_HOME>/searxng/`; nothing on the system changes. An interrupted download or install is recovered by the next one, and the cleanup of old installations also covers the portable Python.
- **S4** On any other platform without a usable system Python, the install fails with a clear error saying Python 3.10 or newer with `venv` is needed.
- **S5** Nothing is downloaded before the user's existing consent. The consent dialog, the web search tab and `docs/` (English and Spanish) stop saying `python3` must be installed and say Python is downloaded when needed, with the measured size.
- **S6** With no system Python, a real install on Linux x86_64 in a temporary `IWF_HOME` ends with SearXNG answering `/search?q=golang&format=json`.

## Tasks

- [x] T1 Portable Python fallback, its tests, UI text and docs (S1-S6). Route: `gentle-ai-worker`. Commits: eac2cc31, 3b6bed83, 7e27dc0d

## Log

- L1 (2027-01-01) User: "Alguna mejora que podamos aplicar a Sear para que no dependa de Python esté instalado?"; proposal accepted with "Si": portable python-build-standalone as fallback, system Python first.
- L2 (2027-01-01) T1 implemented, T1 left unchecked for the parent's review. Portable CPython 3.13.18+20261215 (python-build-standalone install_only_stripped) for linux/amd64, linux/arm64, darwin/amd64, darwin/arm64 and windows/amd64; SHA-256 from the release's SHA256SUMS. Fallback only when no system python is usable or a system venv fails (a pip failure does not fall back). Links kept only inside the folder (no link through a link, no overwrite). Sizes measured: archives 22-32 MB, unpacked 61-92 MB; installed Python folder 96.8 MB on disk, SearXNG installation 258.7 MB with it (linux/amd64). S6 real run on linux/amd64 with PATH without python: GET /search?q=golang&format=json answered 200 JSON. Not verified: macOS, Windows, linux/arm64.
- L3 (2027-01-01) Independent verification fixes: link targets may climb only with leading `..` (`sub/up/..` refused in both orders); the unpacked bound is compared without adding (no int64 wrap); a portable Python that does not start (musl loader missing) fails with "Python 3.10 or newer with venv is needed". Real pinned archives for all five platforms re-verified (SHA-256, unpack only). T1 still unchecked.
- L4 (2027-01-01) S2/S4 verification gaps fixed in 7e27dc0d; full suite passed on the merge (b3ab6b28, before 7e27dc0d); native review review-e99e79d543900abb approved with 4 non-blocking findings (R3-001, R4-001..003), not fixed. One review slice.
- L4 (2027-01-01) Native review R4-001/R4-002 fixed. A portable Python that does not start (exec failure only, never a timeout, cancel, checksum or network error) is recorded in <root>/portable-python-failed for its release, so a later attempt fails without downloading it again; a changed release or a usable system Python is not blocked. When the portable fallback fails, the reasons the system candidates were skipped stay in the error. Docs: Windows is no longer described as unavailable; it runs the same steps and was only run under wine, macOS only cross-compiled. T1 still unchecked.
- L7 (2027-01-01) R4-003 fixed: pip caches in `<root>/pip-cache` (`--cache-dir`, not `--no-cache-dir`; no inherited `PIP_*` cache setting reaches pip); a failed attempt keeps it for the retry and cleanup never takes it for an installation; a successful install removes it, and a removal failure only logs. Gated real run on linux/amd64 passed (34.7 s, GET /search 200 JSON, 28 results). Cache size not measured: the sampler missed the path and the cache is removed on success. T1 still unchecked.
- L6 (2027-01-01) R4-001, R4-002 and the Windows sentence fixed in 4ceb1877; native review review-6a6650cfc249a55e found the remembered failure also covered transient errors (R3-001/R4-001 critical), corrected in 55d83e56 (only ENOENT/ENOEXEC remembered) and approved. Open non-blocking: none worth a change.
