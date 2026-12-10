"""GET /studios/keys/self."""

import _haiven


def main(argv):
    _haiven.parser("Show the studio key's studio, game and permissions.").parse_args(argv)
    return _haiven.call("GET", "/studios/keys/self")


if __name__ == "__main__":
    raise SystemExit(_haiven.execute(main))
