# T013. Generated VMAgent scrape jobs

## Scenario inputs

- `shared-lab/scrape-secret.json` contains the job-only configuration from the sanitized T012 capture.
- `vm-backend/scrape-secret.json` is an ADR-0004 R5 hand edit. The original capture predates the named Secret.
  The fixture has one synthetic job per recorded VMServiceScrape endpoint, with the original namespace, name,
  and zero-based endpoint index. MON-050 retains its port-mismatch finding and the wired controls.
- `denied` and `no-crd` have no scrape Secret fixture. MON-050 remains a limitation because the ServiceMonitor
  list is denied in the former and the VMAgent API is unavailable in the latter.
