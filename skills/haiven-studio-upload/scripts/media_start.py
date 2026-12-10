"""POST /media for one file. The response body stays on stdout.

SHA-256 and upload URLs are written to stderr.
"""

import hashlib
import json
import os
import sys
import uuid

import _haiven

_EXT = {
    ".jpg": ("jpg", "image/jpeg", False),
    ".jpeg": ("jpeg", "image/jpeg", False),
    ".png": ("png", "image/png", False),
    ".webp": ("webp", "image/webp", False),
    ".mp4": ("mp4", "video/mp4", True),
}

_SLOTS = {
    "banner": "heroImage",
    "square": "square",
    "landscape": "landscape",
    "portrait": "portrait",
}


def _kind_of(path, video):
    ext = os.path.splitext(path)[1].lower()
    spec = _EXT.get(ext)
    if spec is None or spec[2] != video:
        if video:
            raise _haiven.UsageError(path + " is not an MP4 video")
        raise _haiven.UsageError(path + " is not a JPEG, PNG or WebP image")
    return spec[0], spec[1]


def _note(payload):
    try:
        doc = json.loads(payload.decode("utf-8")) if payload else None
    except (UnicodeError, json.JSONDecodeError):
        return
    media = doc.get("media") if isinstance(doc, dict) else None
    if not isinstance(media, dict):
        return
    for value in media.values():
        rows = value if isinstance(value, list) else [value]
        for row in rows:
            if not isinstance(row, dict):
                continue
            for name in ("presignedUrl", "thumbnailPresignedUrl"):
                if row.get(name):
                    _haiven._write(sys.stderr.buffer, name + " " + row[name] + "\n")
            for url in row.get("partUrls") or []:
                _haiven._write(sys.stderr.buffer, "partUrl " + url + "\n")


def main(argv):
    p = _haiven.parser("Start an upload for one image or video.")
    _haiven.add_game(p)
    _haiven.add_apply(p)
    p.add_argument("--kind", required=True, choices=["banner", "square", "landscape", "portrait", "screenshot", "video"])
    p.add_argument("--file", required=True)
    p.add_argument("--display-order", type=int, default=0)
    p.add_argument("--title", default="")
    p.add_argument("--thumbnail", default="")
    args = p.parse_args(argv)
    video = args.kind == "video"
    if video and not args.thumbnail:
        raise _haiven.UsageError("video requires --thumbnail")
    if not video and args.thumbnail:
        raise _haiven.UsageError("--thumbnail is only for video")
    file_ext, content_type = _kind_of(args.file, video)
    with open(args.file, "rb") as handle:
        data = handle.read()
    digest = hashlib.sha256(data).hexdigest()
    media_id = str(uuid.uuid4())
    if video:
        thumb_ext, thumb_type = _kind_of(args.thumbnail, False)
        item = {
            "id": media_id,
            "videoTitle": args.title or os.path.basename(args.file),
            "fileExt": file_ext,
            "contentType": content_type,
            "displayOrder": args.display_order,
            "thumbnailFileExt": thumb_ext,
            "thumbnailContentType": thumb_type,
            "fileSize": len(data),
        }
        body = {"videos": [item]}
    elif args.kind == "screenshot":
        body = {"screenshots": [{
            "id": media_id,
            "fileExt": file_ext,
            "contentType": content_type,
            "displayOrder": args.display_order,
        }]}
    else:
        body = {_SLOTS[args.kind]: {"id": media_id, "fileExt": file_ext, "contentType": content_type}}
    _haiven._write(sys.stderr.buffer, "sha256 " + digest + "\n")
    if not args.apply:
        return _haiven.call(
            "POST",
            _haiven.game_path(args.studio, args.game, "/media"),
            body=body,
            apply=False,
        )
    base = _haiven.require_base()
    key = _haiven.require_key()
    raw = _haiven.dumps(body)
    url = base + _haiven.game_path(args.studio, args.game, "/media")
    status, payload = _haiven.transmit("POST", url, raw, key, _haiven.API_TIMEOUT, "application/json")
    sys.stdout.buffer.write(payload)
    _note(payload)
    if 200 <= status < 300:
        return 0
    return 1


if __name__ == "__main__":
    raise SystemExit(_haiven.execute(main))
