.PHONY: build run test vet clean

build:
	go build -o linelens ./cmd/server

run: build
	./linelens

test:
	go test ./...

vet:
	go vet ./...

clean:
	rm -f linelens *.db *.db-wal *.db-shm
