# Security Policy

## Supported Versions

HomeTranslate is maintained by [Sysadmins Media](https://github.com/sysadminsmedia).

Security reports are accepted for:

| Version | Supported |
| ------- | --------- |
| The latest release | Yes |
| The `main` branch | Yes |
| Any other older release | No |

**We only issue security advisories, CVEs, and reporter credit for issues that are present on the
latest release or on `main` at the time of the report.** Nothing else is eligible.

In practice this means:

- **Check `main` before you report.** A large number of reports we receive describe bugs that were
  already fixed, sometimes years earlier. If the code you are looking at does not exist on `main`
  anymore, there is nothing for us to fix and nothing to credit.
- **Reports against an older release are only eligible if the issue still reproduces
  on the latest release or `main`.** "I found this in an old version" is not by itself a valid report if
  the current code is fine. Please state which version or commit you tested.
- **Running an outdated version is not a vulnerability.** If the fix is to upgrade, upgrade.

We are happy to receive good reports and we do credit researchers who follow this. We are not able
to spend maintainer time re-triaging historical code, and automated scans of old container images
are not useful to us.

## What Counts

HomeTranslate handles translations from people the maintainers of a project may not know, holds
write access to their repositories, and runs build scripts from those repositories. Reports about
these boundaries matter most:

- **Repository access.** Reading access tokens, client secrets, webhook secrets or the GitHub App's
  key, or using them on a repository they were not meant for.
- **Accounts.** Signing in as someone else, becoming an admin, or saving and approving translations
  without the right to.
- **Translations.** Getting HTML or script past the checks and into a translated app, or having
  unapproved translations sent when approvals are on.
- **Build scripts.** Getting from the builder container to the server, the database or their
  secrets, or making the server read or write outside a project's folder. Also reading or changing
  anything of another project, or leaving something running after a build.
- **Previews.** Code in a preview reaching the translator's session or the page around it.
- **Webhooks.** Having a delivery accepted without its secret.
- **Private sites.** Seeing projects, translations or previews without signing in when visitors are
  not allowed.

These are known and intended, so they are not vulnerabilities:

- People who can push to a translated repository can run code **inside the builder container**,
  with access to the network, once an admin has turned on the live preview. They can also use up
  its build time and disk space.
- Admins can change every setting of the site, including where translations are sent.
- With GitHub sign-in, anyone with a GitHub account can suggest translations. Approvals exist for
  that.
- Test accounts work when `DEV_LOGIN=1` is set and the site's address is localhost.
- Problems that need changes to the isolation in `compose.yaml`, such as giving the builder
  secrets or the database's network.

[How preview builds are kept apart](docs/hosting.md#how-preview-builds-are-kept-apart) describes
the design.

## Reporting a Vulnerability

Please open a normal public issue for minor security issues or general security inquiries.

For major or critical security issues, please
[open a private GitHub security advisory](https://github.com/sysadminsmedia/hometranslate/security/advisories/new).

Please include:

- The **version or commit hash** you tested against, and confirmation that you checked it still
  reproduces on the latest release or `main`.
- The **role** the attacker has: a visitor, a translator, a reviewer, an admin, or someone who can
  push to a translated repository.
- Steps to reproduce, ideally as concrete requests or a short script.
- What an attacker gains, and any preconditions required (e.g. approvals turned off, a private
  site, a certain sign-in provider, a reverse proxy in front of the app).

We do not take reports at face value, however they were produced. If you used an AI assistant or an
automated scanner, you are accountable for every claim in the report you send: reproduce the issue
yourself against the latest release or `main`, confirm the code you describe still exists there, and
strip anything you have not personally verified. Reports that read as unreviewed tool output —
invented file paths, line numbers, or function names, findings already fixed upstream, or generic
scanner output with no working proof of concept — are closed without assessment. Repeated
submissions of that kind will be treated as spam.
