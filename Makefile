.PHONY: test vet generate check

test:
	go test -race ./...

vet:
	go vet ./...

generate:
	go generate ./...

check: test vet
