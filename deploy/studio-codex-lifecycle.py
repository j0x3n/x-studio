#!/usr/bin/env python3
"""Run the Windows Codex supervisor while this Studio container is running."""

from pathlib import Path
import signal
import subprocess
import sys
import threading


def studio_running():
    try:
        result = subprocess.run(
            ["docker", "ps", "-q",
             "--filter", "label=com.docker.compose.project=x-studio",
             "--filter", "label=com.docker.compose.service=app",
             "--filter", "label=com.docker.compose.oneoff=False",
             "--filter", f"label=com.docker.compose.project.working_dir={Path.cwd()}"],
            capture_output=True, timeout=5, check=True,
        )
        return bool(result.stdout.strip())
    except (subprocess.CalledProcessError, subprocess.TimeoutExpired):
        return None


def stop_supervisor(process):
    process.stdin.close()
    try:
        process.wait(timeout=35)
    except subprocess.TimeoutExpired:
        process.kill()
        process.wait()


def main():
    stop = threading.Event()
    signal.signal(signal.SIGTERM, lambda *_: stop.set())
    signal.signal(signal.SIGINT, lambda *_: stop.set())
    command = sys.argv[1:]
    process = None
    try:
        while not stop.is_set():
            running = studio_running()
            if running:
                if process is None or process.poll() is not None:
                    if process is not None:
                        process.stdin.close()
                    process = subprocess.Popen(command, stdin=subprocess.PIPE)
            elif running is False and process is not None:
                stop_supervisor(process)
                process = None
            stop.wait(3)
    finally:
        if process is not None:
            stop_supervisor(process)


if __name__ == "__main__":
    main()
