"""Holds the totals at the top of CHALLENGES.md to the entries in challenges/.

    python3 docs/checks/challenges-count.py           # the two documents
    python3 docs/checks/challenges-count.py selftest  # break each total, see it refused

The header counts every entry, then sorts them into three groups: found only
on a device (a count alone), met while running one, and the rest (each a count
and a list). A new entry raises the total and joins one group.
RELEASE-CHECKLIST.md repeats the first two numbers. Each file holds the entries
its name says, and CHALLENGES.md links to it.
"""

import pathlib
import re
import sys

DOCS = pathlib.Path(__file__).resolve().parent.parent
ONES = ("zero one two three four five six seven eight nine ten eleven twelve thirteen "
        "fourteen fifteen sixteen seventeen eighteen nineteen").split()
TENS = "twenty thirty forty fifty sixty seventy eighty ninety".split()
ENTRY = re.compile(r"### (\d+)\. \S")
# What a person may have meant as an entry. "#136 named the commit" is prose,
# and "64-bit" and "2026-12-19" are not entry numbers.
NEARLY = re.compile(r"\s*(#\s|#{2,6})\s*(?:CHALLENGES|Defect|[^\w\s]|\s)*(\d+)(?![-\w])", re.I)
FENCE = re.compile(r"\s*(```|~~~)[^`]*$")


def number(word):
    """A count as written, 45 or Forty-five; None for anything else, 100 in words included."""
    word = word.lower()
    if word.isdigit():
        return int(word)
    if word in ONES:
        return ONES.index(word)
    ten, _, one = word.partition("-")
    if ten not in TENS or (one and one not in ONES[1:10]):
        return None
    return 20 + 10 * TENS.index(ten) + (ONES.index(one) if one else 0)


def headings(text):
    """The entries' numbers, and what may hide an entry from the count."""
    entries, nearly, fence = [], [], None
    for at, line in enumerate(text.splitlines(), 1):
        mark = FENCE.match(line)
        if mark and (fence is None or fence[0] == mark[1]):
            fence = None if fence else (mark[1], at)
        elif fence:
            continue
        elif ENTRY.match(line):
            entries.append(int(ENTRY.match(line)[1]))
        elif NEARLY.match(line):
            nearly.append((line.strip(), *NEARLY.match(line).groups()))
    # "#### 1. First cause" inside an entry is a step, not entry 1 again.
    hidden = [f'"{line}" is not counted: an entry is ### <number>. <title>'
              for line, marks, n in nearly if len(marks) < 4 or int(n) not in entries]
    if fence:
        hidden.append(f"the code block opened on line {fence[1]} is never closed, and hides what follows")
    return entries, hidden


def problems(challenges, checklist):
    entries, found = headings(challenges)
    if not entries:
        return ["CHALLENGES.md has no entries: ### <number>. <title>"]
    if entries != list(range(1, len(entries) + 1)):
        at = next(i for i, n in enumerate(entries, 1) if n != i)
        found.append(f"entry {entries[at - 1]} stands where {at} should: number them in order, each once")

    header = re.sub(r"\s+", " ", re.split(r"^#{2,}", challenges, maxsplit=1, flags=re.M)[0])
    totals = re.findall(r"(\d+) defects, (\d+) were found only by", header)
    met = re.search(r"\. ([^.—]+) more — ([\d, and]+) — were met while", header)
    rest = re.search(r"The other ([^.—]+) — ([\d, and]+) — came from", header)
    for phrase, ok in (("<n> defects, <n> were found only by", len(totals) == 1),
                       ("<count> more — <numbers> — were met while", met),
                       ("The other <count> — <numbers> — came from", rest)):
        if not ok:
            found.append(f'the header should say "{phrase}" once, each number written out: '
                         "to reword it, change this check too")
    if not (len(totals) == 1 and met and rest):
        return found
    total, device = map(int, totals[0])

    if total != len(entries):
        found.append(f"the header says {total} defects, and there are {len(entries)} entries")
    listed = []
    for name, group in (("met while running", met), ("the other", rest)):
        numbers = [int(n) for n in re.findall(r"\d+", group[2])]
        if number(group[1]) is None:
            found.append(f'"{name}" says {group[1]}, which this check cannot read: write it in digits')
        elif number(group[1]) != len(numbers):
            found.append(f'"{name}" says {group[1]} and lists {len(numbers)}')
        listed += numbers
    twice = sorted({n for n in listed if listed.count(n) > 1})
    if twice:
        found.append(f"listed twice: {twice}")
    unknown = sorted(set(listed) - set(entries))
    if unknown:
        found.append(f"listed, and not an entry: {unknown}")
    if device + len(listed) != len(entries):
        found.append(f"{device} found only on a device and {len(listed)} listed make "
                     f"{device + len(listed)}, not {len(entries)}: count each new entry in one group")

    repeated = re.findall(r"(\d+) of (\d+) were found only by", re.sub(r"\s+", " ", checklist))
    if not repeated:
        found.append("RELEASE-CHECKLIST.md no longer says how many were found only on a device")
    for d, t in repeated:
        if (int(d), int(t)) != (device, total):
            found.append(f"RELEASE-CHECKLIST.md says {d} of {t}, the header {device} of {total}")
    return found


def misfiled(index, files):
    """Entries in a file whose name does not cover them, and files the index does not link."""
    found = []
    for name, text in files.items():
        span = re.fullmatch(r"(\d+)-(\d+)\.md", name)
        if not span:
            found.append(f"challenges/{name} is not named <first>-<last>.md")
            continue
        # Read joined, an open block in one file would be closed by the next.
        found += [f"challenges/{name}: {h}" for h in headings(text)[1] if "never closed" in h]
        wrong = [n for n in headings(text)[0] if not int(span[1]) <= n <= int(span[2])]
        if wrong:
            found.append(f"challenges/{name} holds {wrong}")
        if f"](challenges/{name})" not in index:
            found.append(f"CHALLENGES.md does not link to challenges/{name}")
    if headings(index)[0]:
        found.append(f"CHALLENGES.md holds {headings(index)[0]} itself: an entry goes in challenges/")
    return found


def selftest():
    good = ("Of\n6 defects, 3 were found only by running against a device. Two\nmore — 2 and 4 — were met while "
            "running one. The other one — 6 — came from reading.\n"
            + "".join(f"\n### {n}. Title\n" for n in range(1, 7)))
    checklist = "3 of 6 were found only by\nrunning"
    cases = {
        "nothing wrong": (good, checklist, None),
        "an entry nobody counted": (good + "\n### 7. Title\n", checklist, "there are 7 entries"),
        "a total raised and no group": (good.replace("Of\n6", "Of\n7") + "\n### 7. Title\n",
                                        "3 of 7 were found only by", "make 6, not 7"),
        "a list longer than its count": (good.replace("2 and 4", "2, 4 and 5"), checklist, "says Two and lists 3"),
        "an entry in both groups": (good.replace("— 6 —", "— 4 —"), checklist, "listed twice: [4]"),
        "a number with no entry": (good.replace("— 6 —", "— 9 —"), checklist, "not an entry: [9]"),
        "a number used twice": (good.replace("### 6.", "### 5."), checklist, "entry 5 stands where 6 should"),
        "a checklist left behind": (good, "3 of 5 were found only by", "says 3 of 5"),
        "a second checklist figure left behind": (good, checklist + "\n2 of 5 were found only by", "says 2 of 5"),
        "the other group's count alone": (good.replace("other one", "other two"), checklist, '"the other" says two'),
        "a checklist wrong in one figure": (good, "2 of 6 were found only by", "says 2 of 6"),
        "a misspelled count": (good.replace("Two\n", "Tow\n"), checklist, "cannot read"),
        "a code block never closed": (good + "\n```\nopen\n\n### 7. Title\n", checklist, "never closed"),
        "prose that opens with inline code": (good + "\n```adb shell``` did it.\n\n### 7. Title\n", checklist,
                                              "there are 7 entries"),
        "numbered steps in an entry": (good + "\n#### 1. First cause\n", checklist, None),
        "a malformed heading with a used number": (good + "\n### 6 Title\n", checklist, "is not counted"),
        "a heading that opens with a date": (good + "\n### 2026-12-19 sweep\n### 64-bit\n", checklist, None),
        "a checklist without the figure": (good, "", "no longer says"),
        "a second total in the header": (good.replace("Two\n", "4 defects, 1 were found only by hand. Two\n"),
                                         checklist, "the header should say"),
        "a hundred in words": (good.replace("other one", "other one hundred"), checklist, "in digits"),
        "a range in a list": (good.replace("2 and 4", "2–4"), checklist, "the header should say"),
        "no entries": ("Of 0 defects", checklist, "has no entries"),
        "a numbered heading in a code block": (good + "\n```\n### 2. Title\n```\n", checklist, None),
        "a number that opens a line of prose": (good + "\n#136 named it\n", checklist, None),
        "a heading with no number": (good + "\n### A check: 1 + 1 = 2\n", checklist, None),
        "Windows line ends": (good.replace("\n", "\r\n"), checklist, None),
        "a reworded header": (good.replace("were met while", "came up while"), checklist, "the header should say"),
    }
    for line in ("### 7 Title", "### 7: Title", "#### 7. Title", "## 7. Title", "###7. Title",
                 "###  7. Title", " ### 7. Title", "### CHALLENGES 7. Title",
                 "### Defect 7. Title", "### #7. Title", "### **7.** Title", "### [7]. Title", "# 7. Title"):
        cases[f"an entry headed {line!r}"] = (f"{good}\n{line}\n", checklist, "is not counted")
    failed = 0
    for name, (challenges, check, want) in cases.items():
        got = problems(challenges, check)
        ok = not got if want is None else any(want in g for g in got)
        failed += not ok
        print(f"{'ok  ' if ok else 'FAIL'} {name}: {got or 'accepted'}")
    index = "[1](challenges/001-100.md) [2](challenges/101-200.md)"
    filed = {"001-100.md": "### 1. Title\n\n### 100. Title\n", "101-200.md": "### 101. Title\n"}
    for name, (page, files, want) in {
        "entries filed by number": (index, filed, None),
        "an entry in the wrong file": (index, {**filed, "101-200.md": "### 100. Title\n"}, "holds [100]"),
        "a file nobody links": (index[:28], filed, "does not link to challenges/101-200.md"),
        "a code block left open in one file": (index, {**filed, "001-100.md": "### 1. Title\n```\n"},
                                                "challenges/001-100.md: the code block opened on line 2"),
        "a file named otherwise": (index, {**filed, "new.md": ""}, "is not named"),
        "an entry left in the index": (index + "\n### 102. Title\n", filed, "holds [102] itself"),
    }.items():
        got = misfiled(page, files)
        ok = not got if want is None else any(want in g for g in got)
        failed += not ok
        print(f"{'ok  ' if ok else 'FAIL'} {name}: {got or 'accepted'}")
    for word, want in {"45": 45, "Forty-five": 45, "seventy-nine": 79, "ninety": 90, "twelve": 12, "many": None, "one hundred": None}.items():
        ok = number(word) == want
        failed += not ok
        print(f"{'ok  ' if ok else 'FAIL'} {word} is {number(word)}")
    return failed


if __name__ == "__main__":
    if sys.argv[1:] == ["selftest"]:
        sys.exit(bool(selftest()))
    if sys.argv[1:]:
        sys.exit(__doc__)
    index = (DOCS / "CHALLENGES.md").read_text(encoding="utf-8")
    files = {p.name: p.read_text(encoding="utf-8") for p in sorted((DOCS / "challenges").glob("*.md"))}
    found = misfiled(index, files) + problems("\n".join([index, *files.values()]),
                                              (DOCS / "RELEASE-CHECKLIST.md").read_text(encoding="utf-8"))
    print("\n".join(found) or "the totals match the entries")
    sys.exit(bool(found))
