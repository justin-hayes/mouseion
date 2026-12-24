"""Test-only model process serving StubProducer through mouseion_nlp.model_process."""

from __future__ import annotations

import sys

from stub_producer import StubProducer

from mouseion_nlp import model_process


def main(argv: list[str] | None = None) -> int:
    args = sys.argv[1:] if argv is None else argv
    if len(args) != 2:
        print(
            "usage: stub_model_process.py <socket_path> <language>",
            file=sys.stderr,
            flush=True,
        )
        return 2
    socket_path, language = args
    return model_process.serve(socket_path, language, StubProducer())


if __name__ == "__main__":
    sys.exit(main())
