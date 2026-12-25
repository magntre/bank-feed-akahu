FROM bufbuild/buf:1.76.0@sha256:d81ef436d89faaffda2f5241ebccc9e4a5a9c3aed626a2dab1a54086b01487ed AS buf

FROM golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS go

FROM go AS tools
COPY --from=buf /usr/local/bin/buf /usr/local/bin/buf

FROM go AS build
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -buildvcs=false -o /bank-feed-akahu ./cmd/bank-feed-akahu
RUN go list -deps -json=Module ./cmd/bank-feed-akahu > /tmp/linked.json \
  && go run ./cmd/notices "$(go env GOROOT)" /notices < /tmp/linked.json

FROM node:25-trixie-slim@sha256:aabbe39553d15ede8a97cc60c9e1a97034ff772afcf696ea42b94e7f5f2ec71b AS peer
COPY scripts/handshake-server.js /server.js
ENTRYPOINT ["node", "/server.js"]

FROM build AS handshake-build
RUN go test -c -o /handshake.test ./internal/platform

FROM scratch AS handshake
COPY --from=handshake-build /handshake.test /
ENTRYPOINT ["/handshake.test"]

FROM build AS fake-build
RUN go build -trimpath -buildvcs=false -o /fake-provider ./cmd/fake-provider

FROM scratch AS fake
COPY --from=fake-build /fake-provider /
ENTRYPOINT ["/fake-provider"]

FROM scratch
COPY --from=build /bank-feed-akahu /src/LICENSE /
COPY --from=build /notices /notices
USER 65532:65532
ENTRYPOINT ["/bank-feed-akahu"]
