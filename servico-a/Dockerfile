FROM golang:1.24-alpine AS build
WORKDIR /app
COPY . .
RUN go build -o servico-a ./

FROM alpine:3.18
COPY --from=build /app/servico-a /servico-a
EXPOSE 8080
CMD ["/servico-a"]
