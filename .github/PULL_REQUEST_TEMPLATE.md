## Summary

<!-- Briefly describe what this Pull Request changes and why. -->

## Related Issue / Discussion

<!-- Closes #... -->

## Verification Checklist

- [ ] `cd web && npm ci && npm run typecheck && npm test && npm run build` passes
- [ ] `go test -race ./pkg/... ./server/... ./relay/... ./supervisor/... ./edgecache/...` passes
- [ ] All Go binaries still build with `CGO_ENABLED=0` (`make build-go`)
- [ ] No secrets, `.env` files, or private keys added
- [ ] **CLA Acceptance:** I have read [`CLA.md`](./CLA.md) and agree to sign the WhySignage Contributor License Agreement via CLA Assistant
