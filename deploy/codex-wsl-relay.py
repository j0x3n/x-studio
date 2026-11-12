#!/usr/bin/env python3
"""Forward Docker TCP streams through Windows stdio; authentication stays in Go."""
import argparse
import os
from pathlib import Path
import signal
import socket
import socketserver
import subprocess
import threading
import time


def same_process(pid, script):
    try:
        args = Path(f"/proc/{pid}/cmdline").read_bytes().split(b"\0")
        return str(script).encode() in args and any(b"python" in arg for arg in args[:1])
    except (OSError, ValueError):
        return False


def stop_process(pid_file, script):
    try:
        pid = int(pid_file.read_text().strip())
    except (OSError, ValueError):
        return
    if same_process(pid, script):
        os.kill(pid, signal.SIGTERM)
        for _ in range(50):
            if not same_process(pid, script):
                break
            time.sleep(0.1)
        else:
            raise RuntimeError("Relay did not stop")
    pid_file.unlink(missing_ok=True)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--listen", default="172.17.0.1")
    parser.add_argument("--port", type=int, default=8767)
    parser.add_argument("--binary")
    parser.add_argument("--target", default="127.0.0.1:8766")
    parser.add_argument("--pid-file", required=True)
    parser.add_argument("--stop", action="store_true")
    args = parser.parse_args()
    script = Path(__file__).resolve()
    pid_file = Path(args.pid_file)
    if args.stop:
        stop_process(pid_file, script)
        return
    if not args.binary or not Path(args.binary).is_file():
        parser.error("--binary must name the Windows bridge executable")
    if pid_file.exists():
        try:
            if same_process(int(pid_file.read_text()), script):
                raise RuntimeError("Relay already running")
        except ValueError:
            pass
        pid_file.unlink(missing_ok=True)

    slots = threading.BoundedSemaphore(8)

    class Handler(socketserver.BaseRequestHandler):
        def handle(self):
            if not slots.acquire(blocking=False):
                return
            proc = None
            try:
                self.request.settimeout(660)
                proc = subprocess.Popen([args.binary, "--relay", "--relay-target", args.target],
                                        stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                        stderr=subprocess.DEVNULL, bufsize=0)

                def upload():
                    try:
                        while True:
                            data = self.request.recv(65536)
                            if not data:
                                break
                            pending = memoryview(data)
                            while pending:
                                written = proc.stdin.write(pending)
                                if not written:
                                    raise BrokenPipeError("Relay input closed")
                                pending = pending[written:]
                    except (OSError, ValueError):
                        pass
                    finally:
                        try:
                            proc.stdin.close()
                        except OSError:
                            pass

                threading.Thread(target=upload, daemon=True).start()
                while True:
                    data = proc.stdout.read(65536)
                    if not data:
                        break
                    self.request.sendall(data)
            except (OSError, ValueError):
                pass
            finally:
                if proc is not None:
                    if proc.poll() is None:
                        proc.terminate()
                    proc.wait(timeout=5)
                slots.release()

    class Server(socketserver.ThreadingTCPServer):
        allow_reuse_address = True
        daemon_threads = True
        request_queue_size = 8

    with Server((args.listen, args.port), Handler) as server:
        pid_file.parent.mkdir(parents=True, exist_ok=True)
        pid_file.write_text(str(os.getpid()))
        def shutdown(*_):
            threading.Thread(target=server.shutdown, daemon=True).start()
        signal.signal(signal.SIGTERM, shutdown)
        signal.signal(signal.SIGINT, shutdown)
        try:
            server.serve_forever()
        finally:
            pid_file.unlink(missing_ok=True)


if __name__ == "__main__":
    main()
