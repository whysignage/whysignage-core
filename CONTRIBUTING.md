# Contributing to WhySignage Core

1. Crea un branch descrittivo a partire da `main`.
2. Rispetta lo stile Go (`gofmt`) e TypeScript (`tsc --noEmit`).
3. Mantieni `CGO_ENABLED=0` funzionante su tutti i binari Go (`server`, `relay`, `supervisor`).
4. Esegui `go test -race ./pkg/... ./server/... ./relay/... ./supervisor/...` e `cd web && npm test && npm run build` prima di aprire una PR.
5. Usa Conventional Commits (`feat:`, `fix:`, `docs:`, `refactor:`, `test:`, `chore:`).
