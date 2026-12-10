"""POST /media/complete and append one provenance line.

204 is uploaded, 202 is scanning, 422 is rejected, and any other answered
status is failed. The line is appended when a response was received.
"""

import json
import os
import sys
import time

import _haiven


def _status(code):
    if code == 204:
        return "uploaded"
    if code == 202:
        return "scanning"
    if code == 422:
        return "rejected"
    return "failed"


def _record(args, status):
    source = args.source or "developer_disk"
    ref = args.source_ref or args.file.replace("\\", "/")
    row = {
        "schema": "haiven.dev/studio-provenance/v1",
        "recorded_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
        "game_id": args.game,
        "media_kind": args.kind,
        "media_id": args.media_id,
        "status": status,
        "file": args.file.replace("\\", "/"),
        "sha256": args.sha256,
        "source": source,
        "source_ref": ref,
        "consent_record": args.consent_record or "",
        "key_id": args.key_id,
    }
    path = args.provenance_file
    if not os.path.isabs(path):
        path = os.path.join(os.getcwd(), path)
    with open(path, "ab") as handle:
        handle.write(json.dumps(row, separators=(",", ":"), ensure_ascii=False).encode("utf-8") + b"\n")


def main(argv):
    p = _haiven.parser("Finish one upload and append a provenance line.")
    _haiven.add_game(p)
    _haiven.add_apply(p)
    p.add_argument("--kind", required=True)
    p.add_argument("--file", required=True)
    p.add_argument("--sha256", required=True)
    p.add_argument("--key-id", required=True)
    p.add_argument("--media-id", required=True)
    p.add_argument("--video-thumbnail", action="append", default=[])
    p.add_argument("--upload-id", default="")
    p.add_argument("--part", action="append", default=[])
    p.add_argument("--source", default="")
    p.add_argument("--source-ref", default="")
    p.add_argument("--consent-record", default="")
    p.add_argument("--provenance-file", default="provenance.jsonl")
    args = p.parse_args(argv)
    body = {"mediaIds": [args.media_id]}
    if args.video_thumbnail:
        body["videoThumbnails"] = args.video_thumbnail
    if args.upload_id:
        parts = []
        for item in args.part:
            number, etag = item.split(":", 1)
            parts.append({"partNumber": int(number), "etag": etag})
        body["uploads"] = [{"mediaId": args.media_id, "uploadId": args.upload_id, "parts": parts}]
    path = _haiven.game_path(args.studio, args.game, "/media/complete")
    if not args.apply:
        return _haiven.call("POST", path, body=body, apply=False)
    base = _haiven.require_base()
    key = _haiven.require_key()
    try:
        status, payload = _haiven.transmit(
            "POST", base + path, _haiven.dumps(body), key, _haiven.API_TIMEOUT, "application/json"
        )
    except Exception:
        raise
    sys.stdout.buffer.write(payload)
    _record(args, _status(status))
    if 200 <= status < 300:
        return 0
    return 1


if __name__ == "__main__":
    raise SystemExit(_haiven.execute(main))
