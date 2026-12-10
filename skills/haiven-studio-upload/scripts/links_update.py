"""PATCH one external link."""

import _haiven


def main(argv):
    p = _haiven.parser("Update one external link.")
    _haiven.add_game(p)
    _haiven.add_apply(p)
    p.add_argument("--id", required=True)
    p.add_argument("--type", required=True)
    p.add_argument("--link", required=True)
    p.add_argument("--label", default="")
    args = p.parse_args(argv)
    item = {"id": args.id, "type": args.type, "link": args.link}
    if args.label:
        item = {"id": args.id, "type": args.type, "label": args.label, "link": args.link}
    return _haiven.call(
        "PATCH",
        _haiven.game_path(args.studio, args.game, "/external-links"),
        body=[item],
        apply=args.apply,
    )


if __name__ == "__main__":
    raise SystemExit(_haiven.execute(main))
