FROM golang:1.26.10-alpine AS build
WORKDIR /src
COPY cmd/scenario-app/main.go ./main.go
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /scenario-app main.go

FROM scratch
COPY --from=build /scenario-app /scenario-app
COPY LICENSE /LICENSE
COPY licenses /licenses
COPY --from=build /usr/local/go/LICENSE /licenses/go-runtime.txt
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/scenario-app"]
