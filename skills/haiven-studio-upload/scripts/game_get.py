"""GET /studios/{studio_id}/apps/{app_id}."""

import _haiven


def main(argv):
    p = _haiven.parser("Read one game.")
    _haiven.add_game(p)
    args = p.parse_args(argv)
    return _haiven.call("GET", _haiven.game_path(args.studio, args.game))


if __name__ == "__main__":
    raise SystemExit(_haiven.execute(main))
