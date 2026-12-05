"""Exercise the sandboxed sharing process extracted from the desktop ZIP."""

import http.client
import json
import os
from pathlib import Path
import plistlib
import select
import struct
import subprocess
import sys
import tempfile
from urllib.parse import parse_qs, urlsplit


def request(link, path, *, payload=None, cookie=""):
    connection = http.client.HTTPConnection(link.hostname, link.port, timeout=3)
    headers = {"Cookie": cookie} if cookie else {}
    if payload is not None:
        headers["Content-Type"] = "application/json"
        headers["Origin"] = f"http://{link.netloc}"
    try:
        connection.request(
            "GET" if payload is None else "POST",
            link.path + path,
            body=None if payload is None else json.dumps(payload),
            headers=headers,
        )
        response = connection.getresponse()
        return response.status, response.getheader("Set-Cookie"), response.read()
    finally:
        connection.close()


def verify_share(process, snapshot):
    process.stdin.write(struct.pack(">Q", len(snapshot)))
    process.stdin.write(snapshot)
    process.stdin.flush()
    ready, _, _ = select.select([process.stdout], [], [], 12)
    if not ready:
        raise AssertionError("The packaged helper did not report readiness")
    response = process.stdout.readline()
    if not response:
        raise AssertionError("The packaged helper closed its status pipe before startup")
    event = json.loads(response)
    assert event["type"] == "ready"
    link = urlsplit(event["url"])
    assert link.hostname == "127.0.0.1"
    key, = parse_qs(link.fragment)["invite"]

    status, visitor_hint, contents = request(link, "")
    assert status == 200 and visitor_hint and b"PocketOrchard" not in contents
    browser_cookie = visitor_hint.split(";", 1)[0]
    status, _, _ = request(link, "search-index.json")
    assert status in (401, 403, 404)

    first = {"tab": "1" * 32, "key": key, "sequence": 1}
    second = {"tab": "2" * 32, "key": key, "sequence": 1}
    operations = "_mdpress_share/"
    status, cookie, _ = request(link, operations + "start", payload=first, cookie=browser_cookie)
    assert status == 204 and cookie
    session_cookie = cookie.split(";", 1)[0]
    status, _, contents = request(link, "", cookie=session_cookie)
    assert status == 200 and b"PocketOrchard" in contents
    status, _, contents = request(link, "search-index.json", cookie=session_cookie)
    assert status == 200 and b"PocketOrchard" in contents
    status, _, _ = request(link, operations + "start", payload=second)
    assert status == 409

    status, _, _ = request(
        link, operations + "close",
        payload={"tab": first["tab"], "sequence": 2}, cookie=session_cookie,
    )
    assert status == 204
    status, _, _ = request(link, operations + "start", payload=second)
    assert status == 204

    process.stdin.close()
    assert process.wait(timeout=8) == 0
    try:
        request(link, "")
    except OSError:
        pass
    else:
        raise AssertionError("The packaged helper kept listening after the owner stopped sharing")


def main():
    helpers = Path(sys.argv[1]).resolve() / "Contents/Helpers"
    share_bundle = helpers / "ReadingShare.app"
    helper = share_bundle / "Contents/MacOS/mdpress-share-server"
    subprocess.run(["codesign", "--verify", "--strict", str(share_bundle)], check=True)
    entitlements = plistlib.loads(subprocess.check_output(
        ["codesign", "-d", "--entitlements", "-", "--xml", str(share_bundle)], stderr=subprocess.DEVNULL
    ))
    assert entitlements == {
        "com.apple.security.app-sandbox": True,
        "com.apple.security.network.server": True,
    }
    with tempfile.TemporaryDirectory(prefix="mdpress-share-package-") as directory:
        work = Path(directory)
        book = work / "book"
        book.mkdir()
        (book / "book.yaml").write_text(
            "book:\n  title: Package verification\n  language: en-US\n"
            "chapters:\n  - title: Welcome\n    file: welcome.md\n",
            encoding="utf-8",
        )
        (book / "welcome.md").write_text("# Welcome\n\nPocketOrchard reading check.\n", encoding="utf-8")
        snapshot = work / "book.zip"
        subprocess.run(
            [str(helpers / "mdpress"), "desktop-share-snapshot", "--source", str(book), "--output", str(snapshot)],
            check=True,
            timeout=20,
        )
        with subprocess.Popen(
            [
                str(helper), "--bind", "127.0.0.1/32", "--allow-loopback",
                "--max-visitors", "1", "--duration-seconds", "45",
            ],
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            cwd=work,
            env={"PATH": os.defpath},
        ) as process:
            try:
                verify_share(process, snapshot.read_bytes())
            finally:
                if process.poll() is None:
                    process.kill()


if __name__ == "__main__":
    main()
