FROM debian:bookworm-slim AS build
RUN apt-get update && apt-get install -y --no-install-recommends cmake g++ make
WORKDIR /src
COPY . .
RUN cmake -S . -B build && cmake --build build && ctest --test-dir build
FROM debian:bookworm-slim
COPY --from=build /src/build/server /server
EXPOSE 8080
STOPSIGNAL SIGTERM
ENTRYPOINT ["/server"]
