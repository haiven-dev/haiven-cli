"""POST one requirement row. Omitted fields stay as they are."""

import _haiven


def main(argv):
    p = _haiven.parser("Create or update one requirement row.")
    _haiven.add_game(p)
    _haiven.add_apply(p)
    p.add_argument("--platform", required=True)
    p.add_argument("--level", required=True)
    p.add_argument("--os")
    p.add_argument("--processor")
    p.add_argument("--memory")
    p.add_argument("--graphics")
    p.add_argument("--storage")
    p.add_argument("--notes")
    args = p.parse_args(argv)
    row = {"osCode": args.platform, "reqType": args.level}
    if args.os is not None:
        row["osDescription"] = args.os
    if args.processor is not None:
        row["processor"] = args.processor
    if args.memory is not None:
        row["memory"] = args.memory
    if args.graphics is not None:
        row["graphics"] = args.graphics
    if args.storage is not None:
        row["storage"] = args.storage
    if args.notes is not None:
        row["notes"] = args.notes
    return _haiven.call(
        "POST",
        _haiven.game_path(args.studio, args.game, "/requirements"),
        body=[row],
        apply=args.apply,
    )


if __name__ == "__main__":
    raise SystemExit(_haiven.execute(main))
