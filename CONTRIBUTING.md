# Contributing

Include tests for observable behaviour and update the README when the public API changes. Tests must never call the real Moamalat endpoints; fake them with `httptest`.

Before submitting a pull request, run:

```sh
gofmt -l .
go vet ./...
go run honnef.co/go/tools/cmd/staticcheck@latest .
go mod tidy -diff
go test -race ./...
```

When a change touches signing or a request body, regenerate `testdata/php_vectors.json` as the README describes and check that it did not change.

Keep code free of comments inside function bodies and of doc comments on struct fields; document behaviour in the README instead.
