FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ENV CGO_ENABLED=0

FROM build AS backend-build
RUN go build -trimpath -o /out/hr-backend ./cmd/server

FROM alpine:3.22 AS backend
WORKDIR /app
COPY --from=backend-build /out/hr-backend /app/hr-backend
USER 65532:65532
EXPOSE 8081
ENTRYPOINT ["/app/hr-backend"]
