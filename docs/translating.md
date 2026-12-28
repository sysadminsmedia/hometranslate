# Translating

Choose a project, then a language. If your language is missing, search for it under **Start a new language** at the bottom of the list. You can type its English name, its own name, a country or a code, with the words in any order: `portuguese brazil`, `Deutsch` or `en-GB`.

The list has every language of ISO 639, their regional versions, and special ones such as `en@pirate`. If your project needs a code that is not there, type it in full.

You need to be signed in to change anything. Drafts live in the open browser tab, so save before closing it.

## Views

- **In the app** shows the real interface with your text highlighted. It changes while you type.
- **List** shows the texts below each other, for getting through many of them.

Projects without a live preview offer **One at a time** instead of **In the app**.

In the app view, choose **Pick text on the screen** and click a text to jump to it, or hold <kbd>Alt</kbd> and click. **Phone size** shows the narrow layout. The menu beside it lists the app's screens.

## Shortcuts

| Keys | What they do |
|---|---|
| <kbd>Ctrl</kbd> <kbd>Enter</kbd> | Save and go to the next text |
| <kbd>Ctrl</kbd> <kbd>S</kbd> | Save and stay |
| <kbd>Alt</kbd> <kbd>↓</kbd> / <kbd>↑</kbd> | Next or previous text |
| <kbd>Ctrl</kbd> <kbd>K</kbd> | Search |

On a Mac, use <kbd>⌘</kbd> in place of <kbd>Ctrl</kbd>.

The buttons above the text field insert characters that are hard to type, such as the ellipsis, dashes, non-breaking spaces and your language's quotation marks.

## Filters

| Filter | Shows texts that |
|---|---|
| To do | have no translation yet |
| To review | wait for approval |
| Outdated | were translated before the original changed. Update the translation, or confirm that it is still right |
| To settle | were changed both here and in the repository. Choose which one to keep |
| Broken | contain a mistake that would break the app |
| On this screen | are visible in the preview right now |
| Draft | you changed but have not saved |

## Placeholders and plurals

Keep everything in braces as it is. The app fills it in: `Hello {name}` might become `Hallo {name}`.

**ICU messages** choose between forms by number. Translate only the text inside the inner braces, and use the forms your language needs (`zero`, `one`, `two`, `few`, `many`, `other`). `other` is required, and `#` becomes the number:

```
{count, plural, one {# item} other {# items}}
{count, plural, one {# rzecz} few {# rzeczy} many {# rzeczy} other {# rzeczy}}
```

**vue-i18n messages** separate the forms with `|`:

```
no items | one item | {count} items
```

A red message means the text would break the app or change its markup, so it cannot be saved. Other notes are only hints. For example, leaving out a placeholder can be right.

## Approvals

Some projects have a reviewer approve translations before they reach the app. Yours is saved right away, and the repository keeps the previous text until then. Changing an approved text means it needs approving again.

## Your name in the project's history

You are the author of the commits with your translations, under the name of the account you signed in with. Your email address is not published. GitHub accounts use GitHub's no-reply address, so the commits still count on your profile.
