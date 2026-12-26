# Bug reports

How a bug is written up and graded. The
[form](https://github.com/mobiumdev/mobium/issues/new?template=bug.yml) asks a
reporter for what only they know. A maintainer fills in the rest.

**First, is it public?** What [SECURITY.md](../SECURITY.md) lists goes through
the Security tab, never an issue: a password or other secret in output, or
something written to a device and left there, among them. When one bug has
both sides, the issue MUST leave the private side out.

## Grades

Every bug MUST have one severity and one priority. Severity is the harm when
it happens. Priority is when it gets fixed. A reporter MAY suggest a severity;
a maintainer sets both, as the labels
`S1` to `S4` and `P1` to `P4`, and says why in one line of the report.

| Severity | Means | For example |
| --- | --- | --- |
| **S1 critical** | Mobium does harm: it acts on the wrong target and reports success, or it loses data, announced or not. What SECURITY.md lists is S1 too, in a private report | a tap lands on another control |
| **S2 major** | Mobium gives a wrong answer that a test would believe, or a main feature fails with no way round it | `logs` says nothing was logged when the page threw |
| **S3 moderate** | a feature fails and says so, and there is a way round it or it is not a main feature | a fill is refused that should pass |
| **S4 minor** | wording, formatting, or an inconvenience | an error names the wrong flag |

| Priority | Means | Default for |
| --- | --- | --- |
| **P1** | fixed before anything else, and before the next release | S1 |
| **P2** | fixed in the next release | S2 |
| **P3** | planned, in no particular release | S3 and S4 |
| **P4** | no plan; a pull request is welcome | |

A way round a wrong answer does not lower it: nobody knows to take it. Between
two severities, take the higher.

A priority MAY leave its default, and the report then says why: an S1 that
needs an unlikely setup, an S4 on the first page of the quick start, or
something that worked in the last release.

## The report

A report a maintainer files, or completes, MUST have these parts, in this
order. A part with nothing to say stays, and says so: "not known", "none", "not
measured".

1. **Title.** What goes wrong, in one sentence, without the cause.
2. **Grade.** `Severity: S2 major. Priority: P2.` and the reason for each.
3. **Summary.** What happened, to whom, in two or three sentences.
4. **Found.** When, where and how: the date, the version or commit, the
   device, and what was being done. Say since which version or change, if known.
5. **Why it happens.** The conditions: what must be true, and what nearby
   case is not affected.
6. **Steps to reproduce.** From a fresh start, with every file they need. Run
   them exactly as written before filing.
7. **Actual result.** What Mobium printed, and what the device or page then held.
8. **Expected result.**
9. **Logs and traces.** `mobium logs`, a [trace](guides/verifier.md), or a crash
   report, when there is one.
10. **Artifacts.** Optional: screenshots, a recording, a test app or page.
11. **Root cause.** The file and function, and how it was shown. Mark what was
    read and not measured. "Not known" is a fine answer.
12. **Environment and setup.** Mobium version, host, device and system, how
    Mobium was called, app and version, anything set up by hand.
13. **Not measured.** What a reader might assume was checked, and was not.

Private data MUST come out of the output, the logs and the pictures first.

## After it is filed

- A bug that is fixed gets an entry in [the last file of the defect
  log](CHALLENGES.md#defects-found), and the pull request says `Fixes #<number>`.
- A grade MAY change. Change the label and the line in the report together.
- An issue the CI workflow opens (`ci-failure`) is graded when somebody finds
  it is a bug.
