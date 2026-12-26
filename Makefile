.PHONY: build web test dev clean

build: web
	mkdir -p bin
	go build -o bin/topdist ./cmd/server

web:
	cd web && npm install && npm run build

test:
	go test ./...

dev:
	TOPDIST_ADDR=:8080 TOPDIST_BASE_URL=http://localhost:8080 go run ./cmd/server

clean:
	rm -f bin/topdist
