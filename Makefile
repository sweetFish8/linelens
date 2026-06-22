.PHONY: build run test vet clean

build:
	go build -o line-bunseki ./cmd/server

run: build
	./line-bunseki

test:
	go test ./...

vet:
	go vet ./...

clean:
	rm -f line-bunseki *.db *.db-wal *.db-shm
