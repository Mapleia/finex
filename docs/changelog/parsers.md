# Parsers

`internal/statement` and the format parsers under `internal/parsers/`.

## The registry picks the parser with the highest confidence

*Where:* `internal/statement` · *Updated:* 2026-11-26

Each parser has a `Detect` function that returns `None`, `Name` (the file name looks right) or `Content` (the file's text matched). `Registry.Detect` asks every parser and returns the one with the highest confidence. If two or more parsers tie at the highest level above `None`, it returns `ErrAmbiguous` instead of choosing. If every parser says `None`, it returns an `*UnsupportedError`. `Registry.Add` panics on a duplicate parser ID, and `All` returns parsers in registration order.

**Why:** A wrong guess would file a statement under the wrong institution and corrupt its balance proof, so a tie is an error the user resolves, never a silent pick by registration order. A duplicate ID is a programming mistake that shows up at start-up, so a panic is enough.

## Reject hints explain a wrong export from a known institution

*Where:* `internal/statement` · *Updated:* 2026-11-26

A parser may set `Reject`. When no parser claims a file, the registry calls each `Reject` and puts the first non-empty answer in `UnsupportedError.Hint`, for example "use balance statements". `Reject` is never consulted when some parser claims the file.

**Why:** Some institutions offer several exports and only one carries what the engine needs. "Unsupported file" leaves the user guessing, while the hint says which file to download.

## `File.Text` is memoized per pdftotext mode

*Where:* `internal/statement` · *Updated:* 2026-11-26

`NewFile` wraps the PDF extractor so that `Text(mode)` runs it once per mode (`-raw`, `-table`) and returns the stored text afterwards. A failed extraction is not stored. With a nil extractor, `Text` returns an error.

**Why:** Every parser's `Detect` reads the file's text, and then `Parse` reads it again. Running `pdftotext` once per parser would make dropping a file several times slower. Failures are left out of the cache so a retry runs the tool again. The extractor is passed in so `statement` stays free of `pdftext` and tests can supply fake text.
