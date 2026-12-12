# Dependency security checks

ChronosBox uses two complementary automated checks:

- **govulncheck** scans the Go packages and their dependency call paths against the Go vulnerability database. It runs for pull requests, pushes to `main`, and on a weekly schedule. The scanner version is pinned in `.github/workflows/security.yml` so workflow behavior does not silently track a moving release.
- **Dependabot** checks the Go module and GitHub Actions ecosystems weekly and proposes dependency update pull requests.

The vulnerability scan is a detection aid, not a proof that the project is secure. Review every update, inspect the affected code paths and release notes, and run the full test suite before merging. A clean scan only means that the scanner found no applicable known Go vulnerabilities in the scanned packages at that time; it does not cover vulnerabilities in the operating system, build environment, or runtime configuration.

The security workflow uses read-only repository permissions and the same immutable GitHub Actions commit pins as the main CI workflow.
