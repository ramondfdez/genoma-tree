FROM golang:1.26-alpine AS build
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/genoma-tree .

FROM alpine:3.21
RUN adduser -D -u 10001 genoma && mkdir -p /data /app/web && chown genoma /data
COPY --from=build /out/genoma-tree /app/genoma-tree
COPY web /app/web
USER genoma
ENV GT_DATA=/data GT_WEB=/app/web GT_ADDR=0.0.0.0:8000
VOLUME /data
EXPOSE 8000
ENTRYPOINT ["/app/genoma-tree"]
CMD ["serve"]
