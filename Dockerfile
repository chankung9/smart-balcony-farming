FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/backend ./cmd/backend
RUN CGO_ENABLED=0 go build -o /out/virtual-node ./cmd/virtual-node

FROM alpine:3.21 AS backend-runtime
RUN addgroup -S backend && adduser -S backend -G backend
COPY --from=build /out/backend /backend
USER backend
EXPOSE 8080
ENTRYPOINT ["/backend"]

FROM alpine:3.21 AS virtual-node-runtime
RUN addgroup -S node && adduser -S node -G node
RUN mkdir -p /var/lib/smart-balcony-node && chown node:node /var/lib/smart-balcony-node
COPY --from=build /out/virtual-node /virtual-node
USER node
ENTRYPOINT ["/virtual-node"]
