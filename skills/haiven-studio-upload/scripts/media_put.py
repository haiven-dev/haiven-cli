"""PUT file bytes, or one slice, to a presigned URL.

The presigned URL is not checked against the API base rules, and the studio
key is not sent. There is no retry.
"""

import hashlib
import sys

import _haiven


def main(argv):
    p = _haiven.parser("PUT bytes to a presigned URL.")
    _haiven.add_apply(p)
    p.add_argument("--url", required=True)
    p.add_argument("--file", required=True)
    p.add_argument("--offset", type=int, default=0)
    p.add_argument("--length", type=int, default=-1)
    p.add_argument("--content-type", default="")
    args = p.parse_args(argv)
    if args.offset < 0 or args.length < -1:
        raise _haiven.UsageError("offset and length must be zero or positive")
    with open(args.file, "rb") as handle:
        if args.offset:
            handle.seek(args.offset)
        data = handle.read() if args.length < 0 else handle.read(args.length)
    digest = hashlib.sha256(data).hexdigest()
    if not args.apply:
        _haiven._write(
            sys.stdout.buffer,
            "PUT " + args.url + "\nsha256 " + digest + "\nsize " + str(len(data)) + "\n",
        )
        return 0
    content = args.content_type or None
    status, payload = _haiven.transmit("PUT", args.url, data, None, _haiven.PUT_TIMEOUT, content)
    sys.stdout.buffer.write(payload)
    if 200 <= status < 300:
        return 0
    return 1


if __name__ == "__main__":
    raise SystemExit(_haiven.execute(main))
