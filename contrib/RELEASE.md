# Release

Releases follow the same process as the tracks of
[getprobo/probo](https://github.com/getprobo/probo), with a single track. Tags
have the form `vX.Y.Z`, which `go install go.probo.inc/mcpgen@latest` requires.

Versions are SemVer in the **0.x** series: bump PATCH for bug fixes only, and
MINOR for everything else.

1. Start from a clean, up-to-date `main` where CI passes.
2. List the changes. Stop if none of them is visible to users.
   ```shell
   git log $(git describe --tags --abbrev=0 --match='v*')..HEAD --oneline
   ```
3. Set the new version in `VERSION`.
4. In `CHANGELOG.md`, move the entries under `## Unreleased` to a new
   `## [X.Y.Z] - YYYY-MM-DD` section, and keep an empty `## Unreleased` above.
5. Commit both files as `Release vX.Y.Z`, without a body.
6. Create an annotated tag: `git tag -a vX.Y.Z -m "vX.Y.Z"`.
7. Push the commit, then the tag separately:
   ```shell
   git push origin main
   git push origin vX.Y.Z
   ```

The [release workflow](../.github/workflows/release.yaml) checks that the tag
matches `VERSION`, runs the tests, and publishes signed binaries.

A version cannot be changed once pushed, because the Go module proxy keeps it.
If a release is broken, publish a new one.
