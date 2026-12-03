"""Generate the APK's notice bundle from the license files in this repository."""
import argparse
from collections import defaultdict
from html.parser import HTMLParser
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
THIRD_PARTY = ROOT / 'third_party'
OUT = ROOT / 'app/src/main/assets/ThirdPartyNotices.txt'


class HtmlText(HTMLParser):
    """Keep license and attribution paragraphs readable in a plain-text asset."""
    def __init__(self):
        super().__init__()
        self.text = []
        self.hidden = False

    def handle_starttag(self, tag, attrs):
        if tag in {'style', 'script'}:
            self.hidden = True
        if tag in {'br', 'p', 'pre', 'div', 'li'}:
            self.text.append('\n')

    def handle_endtag(self, tag):
        if tag in {'style', 'script'}:
            self.hidden = False

    def handle_data(self, data):
        if not self.hidden:
            self.text.append(data)


def render():
    files = [ROOT / 'LICENSE']
    files.extend(sorted(p for p in (THIRD_PARTY / 'licenses').rglob('*') if p.is_file()))
    # A shared license text is reproduced once with every applicable file identified.
    notices = defaultdict(list)
    for path in files:
        contents = path.read_text(encoding='utf-8-sig', errors='strict')
        if path.suffix == '.html':
            parser = HtmlText()
            parser.feed(contents)
            contents = ''.join(parser.text)
        notices[contents].append(path.relative_to(ROOT).as_posix())
    sections = [(THIRD_PARTY / 'README.md').read_text(), (THIRD_PARTY / 'rust-dependencies.txt').read_text()]
    for content, paths in notices.items():
        sections.append('\n'.join(paths) + '\n\n' + content)
    return '\n\n'.join(sections).encode('utf-8')


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--check', action='store_true')
    args = parser.parse_args()
    expected = render()
    if args.check:
        if OUT.read_bytes() != expected:
            raise SystemExit('APK notices differ from the repository license files.')
    else:
        OUT.write_bytes(expected)
