"""DELETE external link ids."""

import _haiven


def main(argv):
    p = _haiven.parser("Remove external links. Repeat --id.")
    _haiven.add_game(p)
    _haiven.add_apply(p)
    p.add_argument("--id", action="append", required=True)
    args = p.parse_args(argv)
    return _haiven.call(
        "DELETE",
        _haiven.game_path(args.studio, args.game, "/external-links"),
        body=args.id,
        apply=args.apply,
    )


if __name__ == "__main__":
    raise SystemExit(_haiven.execute(main))
