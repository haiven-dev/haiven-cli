"""GET /apps/tags with no key."""

import _haiven


def main(argv):
    _haiven.parser("List the public tag catalog. No studio key is sent.").parse_args(argv)
    return _haiven.call("GET", "/apps/tags", auth=False)


if __name__ == "__main__":
    raise SystemExit(_haiven.execute(main))
