from __future__ import annotations

import importlib.util
import subprocess
import sys
from pathlib import Path
from types import ModuleType

import pytest

VERIFIER = Path(__file__).parents[2] / "tools" / "verify-frontend-css-sources.py"
SUCCESS = "Frontend CSS source boundary is explicit, bounded, and reproducible."
STALE = "committed stylesheet is stale before the source-change probe"

BOUNDED_APP_CSS = """\
@layer theme, base, components, utilities;
@import "tailwindcss/utilities.css" layer(utilities) source(none);

@plugin "../../../.tmp/frontend-css/daisyui-5.0.50.mjs" {
  themes: false;
}

@source "../*.templ";
@source "../components.go";
@source "../static/my-books.js";
"""

IMPLICIT_APP_CSS = BOUNDED_APP_CSS.replace(" source(none)", "")
MISSING_SOURCE_APP_CSS = BOUNDED_APP_CSS.replace('@source "../static/my-books.js";\n', "")

# A deterministic stand-in for the Tailwind CLI. It scans the sources the
# stylesheet declares (and, without source(none), the whole webapp tree, like
# Tailwind's implicit source detection) and emits the utility markers present.
TAILWIND = r"""#!SHEBANG
import re
import sys
from pathlib import Path

input_path = Path(sys.argv[sys.argv.index("--input") + 1])
output_path = Path(sys.argv[sys.argv.index("--output") + 1])
css = input_path.read_text(encoding="utf-8")
base = input_path.parent
candidate = re.compile(r"w-\[\d+px\]")
found: set[str] = set()


def scan(path: Path) -> None:
    found.update(candidate.findall(path.read_text(encoding="utf-8", errors="ignore")))


def scan_tree(directory: Path) -> None:
    for child in sorted(directory.rglob("*")):
        if child.is_file():
            scan(child)


for pattern in re.findall(r'@source\s+"([^"]+)"', css):
    for path in sorted(base.glob(pattern)):
        if path.is_dir():
            scan_tree(path)
        else:
            scan(path)
if "source(none)" not in css:
    scan_tree(base.parent)

lines = ["/* fake tailwind */"]
for name in sorted(found):
    escaped = name.replace("[", "\\[").replace("]", "\\]")
    lines.append(f".{escaped} {{ --fixture: 1; }}")
output_path.write_text("\n".join(lines) + "\n", encoding="utf-8")
"""


def load_verifier() -> ModuleType:
    path = VERIFIER
    spec = importlib.util.spec_from_file_location("verify_frontend_css_sources", path)
    assert spec
    assert spec.loader
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


def executable(path: Path, source: str) -> None:
    path.write_text(source, encoding="utf-8")
    path.chmod(0o755)


def make_fixture(
    tmp_path: Path,
    monkeypatch: pytest.MonkeyPatch,
    *,
    app_css: str = BOUNDED_APP_CSS,
    committed_css: str = "/* fake tailwind */\n",
) -> ModuleType:
    root = tmp_path / "root"
    tools = root / "tools"
    tools.mkdir(parents=True)
    cache = root / ".tmp" / "frontend-css"
    cache.mkdir(parents=True)

    executable(tools / "fake-tailwind", TAILWIND.replace("SHEBANG", sys.executable))
    executable(
        tools / "build-frontend-css.sh",
        f"#!{sys.executable}\n"
        "from pathlib import Path\n"
        "print(Path(__file__).with_name('fake-tailwind'))\n",
    )

    webapp = root / "internal" / "webapp"
    styles = webapp / "styles"
    styles.mkdir(parents=True)
    (webapp / "static").mkdir()
    (webapp / "layout.templ").write_text("<div></div>\n", encoding="utf-8")
    (webapp / "components.go").write_text("package webapp\n", encoding="utf-8")
    (webapp / "static" / "my-books.js").write_text("export {};\n", encoding="utf-8")
    (styles / "app.css").write_text(app_css, encoding="utf-8")
    (webapp / "static" / "app.css").write_text(committed_css, encoding="utf-8")
    (cache / "daisyui-5.0.50.mjs").write_text("", encoding="utf-8")

    module = load_verifier()
    monkeypatch.setattr(module, "ROOT", root)
    monkeypatch.setattr(module, "WEBAPP", webapp)
    monkeypatch.setattr(module, "TOOL_CACHE", cache)
    return module


def test_bounded_explicit_sources_pass(tmp_path, monkeypatch, capsys) -> None:
    module = make_fixture(tmp_path, monkeypatch)

    module.main()

    assert capsys.readouterr().out.strip() == SUCCESS


def test_implicit_source_leaks_into_css(tmp_path, monkeypatch) -> None:
    module = make_fixture(tmp_path, monkeypatch, app_css=IMPLICIT_APP_CSS)

    with pytest.raises(SystemExit) as exit:
        module.main()

    assert exit.value.code == "undeclared source leaked into CSS (layout_templ.go): w-[741px]"


def test_missing_declared_source_is_not_emitted(tmp_path, monkeypatch) -> None:
    module = make_fixture(tmp_path, monkeypatch, app_css=MISSING_SOURCE_APP_CSS)

    with pytest.raises(SystemExit) as exit:
        module.main()

    assert exit.value.code == "declared source not emitted (static/my-books.js): w-[735px]"


def test_stale_committed_stylesheet_fails(tmp_path, monkeypatch) -> None:
    module = make_fixture(tmp_path, monkeypatch, committed_css="/* stale */\n")

    with pytest.raises(SystemExit) as exit:
        module.main()

    assert exit.value.code == STALE


def test_script_entry_point_exits_with_failure_status(tmp_path, monkeypatch) -> None:
    make_fixture(tmp_path, monkeypatch, committed_css="/* stale */\n")
    script = tmp_path / "root" / "tools" / "verify-frontend-css-sources.py"
    script.write_bytes(VERIFIER.read_bytes())

    result = subprocess.run(  # noqa: S603 -- fixed argv, script built by the test
        [sys.executable, str(script)], capture_output=True, text=True, check=False
    )
    assert result.returncode == 1
    assert STALE in result.stderr

    # Compile under the verifier's own name so coverage sees the __main__
    # guard, but hand it a fixture __file__ so ROOT resolves inside tmp_path.
    code = compile(VERIFIER.read_text(encoding="utf-8"), str(VERIFIER), "exec")
    with pytest.raises(SystemExit) as exit:
        exec(code, {"__name__": "__main__", "__file__": str(script)})  # noqa: S102
    assert exit.value.code == STALE
