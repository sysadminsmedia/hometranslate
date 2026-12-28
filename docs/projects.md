# Projects

Admins add projects under **Admin**, **Projects**, **Add project**. The repository describes its own files in [`.hometranslate/project.yaml`](repository.md). What needs trust, such as access and where commits go, is set on the site.

Settings for Homebox are included. Choose them under **Settings to use** while the repository has no `.hometranslate` folder of its own.

## Access to the repository

A public repository can be read without any access. Sending translations back needs one of these:

### GitHub App

Best for repositories on github.com. The site gets its own app, which reaches only the repositories you choose and reports pushes by itself.

1. Open the site at its public address, not on localhost. GitHub has to reach it.
2. Under **Admin**, **GitHub**, enter the organization that owns the repositories, or leave it empty for your own account. Choose **Create the app on GitHub** and confirm there.
3. GitHub then asks which repositories the app may use.
4. In the project's settings, choose the app under **Access**.

The app asks for write access to contents and pull requests. For each project the site requests short-lived tokens that work only for that project's repository.

The app belongs to one account and can only be installed there. For repositories elsewhere, or on GitHub Enterprise, use a token.

### Access token

For Forgejo, Gitea, and GitHub without the app. On GitHub, create a fine-grained token for the repository that can read and write **Contents** and **Pull requests**. On Forgejo or Gitea, the token's account needs write access to the repository.

Tokens are stored encrypted and are never shown again.

## Webhook

With the GitHub App there is nothing to set up.

Otherwise, the project's overview shows an address and a secret. Add them as a webhook in the repository, with content type `application/json` and push events only. Without a webhook the site still checks for changes every 10 minutes, which you can adjust.

## Sending translations

| Setting | What happens |
|---|---|
| Not yet, only collect them | Nothing is sent |
| As a pull request | One pull request, which updates itself until it is merged |
| Straight to the branch | Commits go directly to the branch |

Finished translations are sent every 15 minutes, or at once with **Send now**.

- Each translator gets their own commit, as its author.
- Only messages that changed are touched. Key order and formatting stay as they are.
- The pull request's branch, `hometranslate` by default, is overwritten each time. Do not commit to it yourself.
- If the branch is protected, use pull requests, or allow the app or token to push.

Texts changed both on the site and in the repository are not sent until a translator has chosen one.

## Approvals

With approvals on, only translations approved by a reviewer are sent. Choose reviewers on the project's overview, for one language or for all. Admins can approve every language.

## README images

The project's overview has an **image** section that creates the Markdown for you:

| Image | Address |
|---|---|
| Whole project | `/badge/<project>/status.svg` |
| Chart of all languages | `/badge/<project>/languages.svg` |
| One language | `/badge/<project>/de.svg` |

```markdown
[![Translations](https://translate.example.com/badge/my-app/languages.svg)](https://translate.example.com/my-app)
```

They only load for visitors if **Anyone may look without signing in** is on under **Admin**, **Site**.

## Removing a project

Its translations stay in the database and come back if you add the project again with the same short name.
