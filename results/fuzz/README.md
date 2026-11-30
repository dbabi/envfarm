# Fuzzing the parsers a sandbox can reach

The tape server, the tape loader and the grade parser read bytes a hostile policy controls: the raw HTTP it writes
to the tape socket, the request bodies that become match keys, and (through a recorded run) the tape its own
requests produce. `internal/tape/fuzz_test.go` and `internal/episode/fuzz_test.go` fuzz them.

Each target ran 90 s on an Apple M5 Pro (arm64), Go 1.26.11:

```
go test -run='^$' -fuzz='^<Target>$' -fuzztime=90s ./internal/tape
go test -run='^$' -fuzz='^<Target>$' -fuzztime=90s ./internal/episode
```

| target | package | execs | what it checks |
|---|---|---|---|
| FuzzCanonical | tape | 8,829,005 | Canonical is idempotent and only ever rewrites a body that is exactly one JSON value |
| FuzzKey | tape | 3,706,850 | two requests share a key exactly when method, path and body (as an upstream would read it) match |
| FuzzRecorder | tape | 61,647 | record then replay: the path keyed, taped and sent all agree; the tape reloads unchanged; replay gives the record's answer, refusals included |
| FuzzReplayer | tape | 11,404,984 | a replayer answers each request from an interaction under its own key, in order, and refuses past the limits |
| FuzzLoad | tape | 100,047 | any JSON loads without panic, and a loaded tape round-trips through Save and Load |
| FuzzParseGrade | episode | 8,357,619 | parseGrade never returns passed > total and never panics |
| FuzzCountSteps | episode | 9,529,478 | countSteps never panics and counts only patch events |

Plain `go test ./...` runs the seed corpus and every saved regression input below.

## Crashes found and fixed

The fuzzers found four defects in the request matcher and loader; all are fixed in this change, and the crashing
inputs are committed under `internal/tape/testdata/fuzz/` as regression seeds.

1. **Canonical dropped trailing bytes** (`internal/tape/testdata/fuzz/FuzzCanonical/c1e41dab2f3ed3f7`). `Canonical("0}0")`
   returned `"0"`: `json.Decoder.Decode` read the `0` and `Decoder.More` reported nothing after it, so the `}0` was
   lost. Two different bodies then shared a key. Fixed: after decoding one value, require `Decoder.Token` to return
   `io.EOF`, so the whole body must be that one value.
2. **Keys collided on the same cause** (`.../FuzzKey/241a81b8ed90dc71`): `0` and `0}00` keyed the same, through the
   Canonical bug above. Fixed with it.
3. **The recorder taped a path it did not send** (`.../FuzzRecorder/ca3efa58b9871e07` and `945d5caa95cb5ffe`): a target
   with an empty query (`/x?`) or a stray `#` was keyed and taped from `r.URL.RequestURI()` but forwarded from a URL
   built separately, so the two forms disagreed and a replay could miss. Fixed: the upstream request copies r.URL's
   path and query fields (RawQuery and ForceQuery included) instead of re-parsing the target, so the keyed, taped and
   sent targets are one URL's RequestURI by construction.
4. **A status outside the HTTP range panicked the replayer**: a tape with `status: 0` made `writeResponse` call
   `WriteHeader(0)`, which panics. Fixed: `Load` rejects an interaction whose status is not 100-599, and
   `writeResponse` falls back to 500 if one ever reaches it.
