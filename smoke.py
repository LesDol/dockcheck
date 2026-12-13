"""Run against the local Docker image. Uses only Python's standard library."""
import socket
import subprocess
import time
import json
from pathlib import Path


def docker(*args):
    return subprocess.check_output(["docker", *args], text=True).strip()


port = ""
for attempt in range(2):
    cid = docker("run", "-d", "-p", f"127.0.0.1:{port}:8080", "localhost/dockcheck:dev")
    try:
        host, port = docker("port", cid, "8080/tcp").split(":")
        assert host == "127.0.0.1"
        address = (host, int(port))
        for _ in range(50):
            try:
                client = socket.create_connection(address, timeout=2)
                break
            except OSError:
                time.sleep(.1)
        else:
            raise RuntimeError("no listener")
        with client, client.makefile("rb") as stream:
            client.sendall(b"PING\nPING\n")
            assert stream.readline() == stream.readline() == b"PONG\n"
            client.sendall(b"PI")
            time.sleep(.1)
            client.sendall(b"NG\n")
            assert stream.readline() == b"PONG\n"
        with socket.create_connection(address, timeout=2) as client:
            client.sendall(b"a" * 65)
            assert client.recv(1) == b""
        with socket.create_connection(address, timeout=2) as client, client.makefile("rb") as stream:
            client.sendall(b"PING\n")
            assert stream.readline() == b"PONG\n"
            docker("stop", "-t", "3", cid)
            assert docker("logs", cid).splitlines() == ["READY", "TERM_RECEIVED", "EXIT_CLEAN"]
            state = json.loads(docker("container", "inspect", cid))[0]["State"]
            assert state["ExitCode"] == 0
            sample = {k: state[k] for k in ("Status", "OOMKilled", "ExitCode", "Error")}
            Path("testdata/docker.json").write_text(json.dumps([{"State": sample}]) + "\n")
            print("PASS", address, sample)
    finally:
        docker("rm", "-f", cid)
