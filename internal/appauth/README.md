# appauth

How `gh nibfin` proves who the user is to the Nibfin Worker: a Nibfin App user
token, normally from GitHub's device flow. See the package comment in
`appauth.go`.

## The token file in an unattended run

A run with nobody to enter a device code can use a user token that does not
expire, issued by an App whose user-token expiry is turned off. Write it to the
token file before running `gh nibfin`.

**The file holds a credential.** Do not commit it, log it or print it.

### Path

`<user config dir>/nibfin/auth/<gh user id><profile suffix>.json`

- `<user config dir>` is what Go's `os.UserConfigDir` returns:
  - Linux and other Unix systems: `$XDG_CONFIG_HOME` when set, else
    `$HOME/.config`;
  - macOS: `$HOME/Library/Application Support`;
  - Windows: `%AppData%`.
- `<gh user id>` is the numeric id of the account `gh` is signed in as.
- `<profile suffix>` is `-<NIBFIN_PROFILE>` when `NIBFIN_PROFILE` is set, and
  empty otherwise.

Give the file mode 0600, in a directory with mode 0700.

### Fields

The file is one JSON object:

```json
{
  "client_id": "<client id of the App>",
  "user_id": 12345,
  "login": "<gh login>",
  "access_token": "ghu_..."
}
```

| Field | Value |
| --- | --- |
| `client_id` | The client id of the App the profile uses (see `internal/nibfinapp`). |
| `user_id` | The numeric id of the `gh` account. |
| `login` | The account's login. Informational only. |
| `access_token` | The user token, `ghu_...`. |
| `access_expires_at` | Omitted, `null` or `"0001-01-01T00:00:00Z"`: the token does not expire. |
| `refresh_token` | Omitted or empty for a token that does not expire. |
| `refresh_expires_at` | Omitted for a token that does not expire. |

### What gh does with the file

- A file with another `client_id` or `user_id`, or a damaged one, is ignored.
- When GitHub or the Worker refuses the token, the file is deleted. `gh` does
  not bring it back: place the token again.
- `gh` rewrites the file only after a device flow or a refresh.
