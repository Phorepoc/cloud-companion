# Contributing

## Licence of contributions

Phorepoc is dual-licensed: the code is published under the GNU Affero General Public License, version 3 only, and the
founder, Kyriakos Bompotis, also offers it under separate commercial licences. To keep that possible, every
contribution needs this grant, which you give by opening a pull request:

> I license my contribution to the public under the licence of the files it changes (`AGPL-3.0-only`, with this
> repository's additional terms and exceptions). I also grant Kyriakos Bompotis, as the founder of Phorepoc, a
> perpetual, worldwide, non-exclusive, royalty-free, irrevocable licence to use, modify, sublicense and relicense my
> contribution under any terms, including proprietary ones. I wrote the contribution myself, or I have the right to
> submit it under these terms, and I keep my own copyright in it.

Add your name to `AUTHORS` in your first pull request, and sign off your commits (`git commit -s`), which says you
agree to the above and to the Developer Certificate of Origin (https://developercertificate.org/). Code taken from
another project keeps its own licence and header; say where it comes from in the pull request, and add it to `NOTICE`.

## Writing docs

The README and `docs/` are for the people who run Cloud Companion and connect devices to it. Write for them:

- **Say what it is and how to use it.** What the feature does, how to turn it on, what to type or tap, its settings and
  its API. Nothing else.
- **Describe it as it is now.** No history ("used to", "replacing"), no dates, no plans ("not yet", "later"), no test
  runs, test machines or measurements, no notes on why something was decided. These go in commit messages.
- **Write like a product manual.** Follow the voice of Apple, Microsoft or Nokia user guides: professional, neutral and
  precise. Address the reader as "you", in the present tense. Name sections after tasks ("Turn on Browser", "Pair a
  phone"); write procedures as numbered steps; put settings and API calls in tables. Use the exact names of screens and
  controls, in bold (**Settings → Features**). Use correct technical terms without over-explaining them, and leave out
  filler and asides. `docs/browser.md` is the model.
- **Screenshots match the current release.** Change or remove them in the same pull request that changes the screen.

`scripts/check-docs.sh` checks the wording and that every image exists; it runs before each commit and in CI.
