"""GET the game's media."""

import _haiven


def main(argv):
    p = _haiven.parser("List store art, screenshots and videos.")
    _haiven.add_game(p)
    args = p.parse_args(argv)
    return _haiven.call("GET", _haiven.game_path(args.studio, args.game, "/media"))


if __name__ == "__main__":
    raise SystemExit(_haiven.execute(main))
