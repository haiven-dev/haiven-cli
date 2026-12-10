"""PATCH the long description."""

import _haiven


def main(argv):
    p = _haiven.parser("Set the long description.")
    _haiven.add_game(p)
    _haiven.add_apply(p)
    p.add_argument("--value", required=True)
    args = p.parse_args(argv)
    return _haiven.call(
        "PATCH",
        _haiven.game_path(args.studio, args.game),
        body={"longDescription": args.value},
        apply=args.apply,
    )


if __name__ == "__main__":
    raise SystemExit(_haiven.execute(main))
