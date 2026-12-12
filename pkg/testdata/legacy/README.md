# Legacy Action API compatibility fixtures

These synthetic fixtures contain documentation-range addresses and invented client identifiers; no router response or credential is included.

The `.prom` files were recorded from the unchanged `pkg/exporter.go` at base commit `967ea61` using the SDK versions pinned in `go.mod`, before adding the logging and nil-error safety fixes. Do not regenerate them to accommodate v4 normalization changes. `GOWORK=off go test ./pkg/...` compares complete, sorted Prometheus families (names, types, labels and values) against this baseline.

- `all.prom`: three default collectors, both client protocols, first CPU index, original memory/rate units, absent interface check and `connect_num="--"` legacy behavior.
- `partial.prom`: IPv6 failure retains IPv4 metrics and host up, but flags the LAN collector failed.
- `failed.prom`: every collector fails, host down and no business metrics.
- `system.prom`: explicit sysStat module only.

Interface check timestamps are deliberately invalid in the fixture so the released collector's uptime is deterministically zero. The host uptime remains the fixture value. A separate httptest freezes initial cookie expiration, SDK login retries and recovery on the following scrape. This suite intentionally preserves old semantics, including ones the v4 path improves.
