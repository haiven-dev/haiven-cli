"""DELETE media ids."""

import _haiven


def main(argv):
    p = _haiven.parser("Remove media. Repeat --media-id.")
    _haiven.add_game(p)
    _haiven.add_apply(p)
    p.add_argument("--media-id", action="append", required=True)
    args = p.parse_args(argv)
    return _haiven.call(
        "DELETE",
        _haiven.game_path(args.studio, args.game, "/media"),
        body=args.media_id,
        apply=args.apply,
    )


if __name__ == "__main__":
    raise SystemExit(_haiven.execute(main))
