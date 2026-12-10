"""POST /studios/{studio_id}/apps."""

import _haiven


def main(argv):
    p = _haiven.parser("Create a draft game.")
    _haiven.add_studio(p)
    _haiven.add_apply(p)
    p.add_argument("--name", required=True)
    args = p.parse_args(argv)
    return _haiven.call(
        "POST",
        "/studios/" + args.studio + "/apps",
        body={"name": args.name},
        apply=args.apply,
    )


if __name__ == "__main__":
    raise SystemExit(_haiven.execute(main))
