"""PATCH the publisher list."""

import _haiven


def main(argv):
    p = _haiven.parser("Set the publisher names. Repeat --value once per name.")
    _haiven.add_game(p)
    _haiven.add_apply(p)
    p.add_argument("--value", action="append", required=True)
    args = p.parse_args(argv)
    return _haiven.call(
        "PATCH",
        _haiven.game_path(args.studio, args.game),
        body={"publishers": args.value},
        apply=args.apply,
    )


if __name__ == "__main__":
    raise SystemExit(_haiven.execute(main))
