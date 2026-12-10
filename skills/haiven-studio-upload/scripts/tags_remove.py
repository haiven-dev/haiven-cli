"""DELETE tag ids from the game."""

import _haiven


def main(argv):
    p = _haiven.parser("Remove tags. Repeat --tag with each tag id.")
    _haiven.add_game(p)
    _haiven.add_apply(p)
    p.add_argument("--tag", action="append", required=True)
    args = p.parse_args(argv)
    return _haiven.call(
        "DELETE",
        _haiven.game_path(args.studio, args.game, "/tags"),
        body=args.tag,
        apply=args.apply,
    )


if __name__ == "__main__":
    raise SystemExit(_haiven.execute(main))
