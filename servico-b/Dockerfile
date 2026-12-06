FROM golang:1.24-alpine AS build
WORKDIR /app
COPY . .
RUN go build -o servico-b ./

FROM alpine:3.18
COPY --from=build /app/servico-b /servico-b
EXPOSE 8081
CMD ["/servico-b"]
