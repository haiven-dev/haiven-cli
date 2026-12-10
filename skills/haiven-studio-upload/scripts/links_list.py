"""GET the game's external links."""

import _haiven


def main(argv):
    p = _haiven.parser("List external links.")
    _haiven.add_game(p)
    args = p.parse_args(argv)
    return _haiven.call("GET", _haiven.game_path(args.studio, args.game, "/external-links"))


if __name__ == "__main__":
    raise SystemExit(_haiven.execute(main))
