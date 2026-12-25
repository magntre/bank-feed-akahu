FROM golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS go

FROM go AS tools

FROM go AS build
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -buildvcs=false -o /bank-feed-akahu ./cmd/bank-feed-akahu

FROM build AS fake-build
RUN go build -trimpath -buildvcs=false -o /fake-provider ./cmd/fake-provider

FROM scratch AS fake
COPY --from=fake-build /fake-provider /
ENTRYPOINT ["/fake-provider"]

FROM scratch
COPY --from=build /bank-feed-akahu /src/LICENSE /
USER 65532:65532
ENTRYPOINT ["/bank-feed-akahu"]
