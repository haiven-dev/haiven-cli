"""POST /media/parts to renew presigned part URLs."""

import _haiven


def main(argv):
    p = _haiven.parser("Renew presigned URLs for video parts. Repeat --part.")
    _haiven.add_game(p)
    _haiven.add_apply(p)
    p.add_argument("--media-id", required=True)
    p.add_argument("--upload-id", required=True)
    p.add_argument("--part", action="append", required=True, type=int)
    args = p.parse_args(argv)
    return _haiven.call(
        "POST",
        _haiven.game_path(args.studio, args.game, "/media/parts"),
        body={"mediaId": args.media_id, "uploadId": args.upload_id, "partNumbers": args.part},
        apply=args.apply,
    )


if __name__ == "__main__":
    raise SystemExit(_haiven.execute(main))
