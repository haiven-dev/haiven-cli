"""GET /studios/apps/steam/import."""

import _haiven


def main(argv):
    p = _haiven.parser("Read Steam store text for one app id.")
    p.add_argument("--steam-id", required=True)
    args = p.parse_args(argv)
    return _haiven.call("GET", "/studios/apps/steam/import", query={"steamID": args.steam_id})


if __name__ == "__main__":
    raise SystemExit(_haiven.execute(main))
