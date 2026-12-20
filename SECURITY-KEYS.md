# Security Keys preview

Security Keys is off by default. It uses USB FIDO2 authenticators with a PIN and a deliberate touch, including compatible YubiKeys. Use two different physical devices: one primary and one spare. The preview does not change SSH, disk unlock, the login keyring, or an existing password. It does not accept a certificate or a credential file as proof of recovery.

## Before you start

- Use a test machine or a recoverable VM with USB passthrough. Keep an independent administrator session open while testing and make sure you know your account password.
- Install matching `pam_u2f.so` and `pamu2fcfg` from **pam-u2f 1.4 or later**, plus `pamtester`. Older distribution builds are not supported by the preview. Screen unlock also needs the desktop user's normal permission to use the USB FIDO device.
- Install the WhiteRose package containing the preview. It installs isolated PAM files and does **not** edit your distribution's existing authentication stacks.

## Enroll and recover

1. Open **Settings → Security Keys → Primary key → Enroll**. Approve the change as an administrator. Connect only the primary key, enter its FIDO2 PIN, and touch it. Repeat the PIN and touch when asked to verify it. The enrollment is saved only after verification.
2. Disconnect the primary and enroll the spare the same way. The two slots do not prove physical separation; use distinct devices and test each with the other unplugged. Use **Refresh** in Settings after the terminal command finishes.
3. Turn on **Screen unlock**. Verify your existing account password when prompted. Lock the screen and choose **Use a security key**. Enter your key's PIN, then touch the key. Try each key separately, then unplug both and verify that the password still unlocks the screen.
4. To retire or replace a key, choose **Revoke…** and verify the other key or your existing account password after administrator approval. Revocation removes the old credential from every WhiteRose surface. If the last key is removed, all four switches turn off. Enroll the replacement into the vacant slot. Hiding the Settings module does not turn off authentication or delete credentials.

PINs go directly to the system FIDO2 tools or the isolated lock-screen PAM prompt. They are not stored in Settings, sent to the keyring, or shown as an account password. If the keyring is locked, use its existing password prompt.

## The other three switches

Boot sign-in, `sudo`, and graphical admin approvals **require a site-reviewed PAM integration**. Settings leaves them unavailable until the administrator has added the service's dedicated include. There is no automatic patch for arbitrary PAM configurations.

| Switch | Existing service file under `/etc/pam.d` | WhiteRose include |
| --- | --- | --- |
| Sign in after boot | `gdm-password`, `sddm`, or `lightdm` | `whiterose-security-key-signin` |
| `sudo` | `sudo` | `whiterose-security-key-sudo` |
| Graphical admin approvals | `polkit-1` | `whiterose-security-key-polkit` |

The opt-in is recognized when the intended service has an `auth include <WhiteRose include>` line. This is **not** a universal instruction to add it at the top of a PAM file. The include offers an alternative to the password; it must be placed at the password decision point, after required auth restrictions and before the existing password path. Preserve all required authentication controls, subsequent account/session checks, and the password fallback. Do not add the include to `common-auth`, `system-auth`, `password-auth`, `other`, or an SSH or disk-unlock stack. If you cannot identify a safe insertion point, leave that surface off. Graphical approvals retain polkit's existing policy about when to prompt.

Keep the administrator session open. For each configured service, test password fallback with both keys removed, then enable just that surface and test primary, spare, and an unregistered key. If anything fails, use the administrator session to turn the surface off and restore the vendor service file. Remove site-local includes before uninstalling the preview, and revoke both keys before renaming, deleting, or reusing a local account name.

Leave the surface off if your PAM service cannot access the authenticator or mappings under the host's security policy. Do not disable SELinux or loosen sensitive file permissions to get the preview working. Revocation takes effect for new PAM conversations; it does not terminate existing sessions or clear cached administrator approvals.

For administration from a trusted terminal:

```sh
sudo whiterosed security-keys-root verify "$(id -un)" spare
sudo whiterosed security-keys-root revoke "$(id -un)" primary password
sudo whiterosed security-keys-root disable "$(id -un)" signin
```

The terminal commands and Settings use the same administrator-owned state under `/etc/whiterose-security-keys`. Backup and recovery of the login keyring is a separate feature.
