FROM node:24-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /web/dist web/dist
RUN CGO_ENABLED=0 go build -trimpath -o /deplo ./cmd/deplo

FROM alpine:3
RUN apk add --no-cache ca-certificates git docker-cli docker-cli-buildx
COPY --from=build /deplo /usr/local/bin/deplo
EXPOSE 8080 8081
ENTRYPOINT ["deplo"]
