FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/backend ./cmd/backend

FROM alpine:3.21
RUN addgroup -S backend && adduser -S backend -G backend
COPY --from=build /out/backend /backend
USER backend
EXPOSE 8080
ENTRYPOINT ["/backend"]
