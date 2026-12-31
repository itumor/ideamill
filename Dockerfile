FROM golang:1.26-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ideamill ./cmd/ideamill \
 && mkdir -m 0700 /out/data

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/ideamill /ideamill
# A new volume takes over the owner of this folder, so that the program can write there.
COPY --from=build --chown=65532:65532 /out/data /data
ENV IDEAMILL_DATA=/data
USER 65532:65532
ENTRYPOINT ["/ideamill"]
CMD ["serve"]
