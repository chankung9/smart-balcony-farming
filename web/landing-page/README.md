# Partner recruitment landing page

This standalone, Thai-language page invites agricultural partners to discuss
potential collaboration. It is based on the approved V1.18 HTML. Its farm
dashboard uses simulated data only; it is not connected to the management
dashboard or IoT infrastructure. The application form supports real submissions through Formspree when a public
form ID is configured in the production Cloudflare Pages build. Without the
ID, including the Cloudflare development preview, it remains **review only**
with no transmission or storage. The two-day response commitment applies
after an application is actually received.

## Files and local development

- `index.html`: page content and SVG network overlay.
- `assets/css/style.css`: layout, responsive rules, and animation styling.
- `assets/js/main.js`: navigation, form validation/submission, status feedback, and scroll effects.
- `assets/js/form-config.js`: blank public Formspree ID for review-only builds.
- `build-cloudflare.sh`: stages static assets and injects the public form ID.
- `assets/js/dashboard.js`: simulated dashboard data and tab controls.
- `assets/js/searchable-dropdown.js`: reusable province and sector pickers.
- `assets/js/hero-animation.js`: sensor-to-node-to-cloud animation.
- `assets/images/hero-banner.png`: original embedded hero image.

Serve this directory with any static HTTP server, for example:

```powershell
cd web\landing-page
python -m http.server 8000
```

The example requires Python 3; alternatively, open `index.html` directly in
a modern browser. No build step or backend is required. All site assets use relative paths, including
the image URL relative to the stylesheet, so the project Pages subpath works.
Keep replacement assets in `assets/` and check their paths from the deployed
project URL. The hero image and SVG coordinates are a matched pair; do not
replace one without checking alignment at desktop and mobile sizes.

## Animation

The SVG paths and overlay use the original 1254-by-1254 coordinate space.
SVG animation moves packets along the paths; JavaScript pauses it on mouse
hover, when the document is hidden, or when requested with touch or keyboard.
Reduced motion starts paused. Scroll reveal animations are disabled for
reduced motion.

## Automated submission logic tests

From this directory, run `node --test tests/form.test.cjs` with Node.js 18+
and `sh -n build-cloudflare.sh`. These use synthetic fields, mocked DOM
controls and a mocked fetch response; they never contact Formspree. They
are not a replacement for the live acceptance check below.

## Cloudflare Pages (selected production hosting)

Cloudflare Pages is now the sole selected landing-page host, linked to
`chankung9/smart-balcony-farming` (the portfolio project remains separate).
Use these settings:

| Setting | Value |
| --- | --- |
| Framework preset | None |
| Production branch | main |
| Production URL | https://smart-balcony-farming.pages.dev/ |
| Preview branch | develop only |
| Development URL | https://develop.smart-balcony-farming.pages.dev/ |
| Preview environment variables | No FORMSPREE_FORM_ID |
| Root directory | web/landing-page |
| Build command | sh build-cloudflare.sh |
| Build output directory | dist |
| Production environment variable | FORMSPREE_FORM_ID (public ID only, not the full URL) |

The build copies **only** index.html and assets into dist. No backend, npm
dependencies, or database are deployed. The production form is disabled when
the variable is absent and branch previews remain review-only even if the ID
is configured. The generated ID is public, not a secret; keep it configured only in the
production environment and never commit an API
key, password, recipient address, or submitted data.

### Formspree setup and launch gate

1. Create a Formspree form named Smart Balcony Farming — Partner Applications.
   Verify the owner's receiving email in Formspree and enable notification
   delivery. Copy the public ID from its /f/ URL. Do not require an applicant
   email field: the existing form uses LINE or phone.
2. Before collecting real personal information, the owner must confirm the
   on-page purpose and consent wording, a contact route for data requests,
   access and deletion/retention rules for the inbox and email, and the
   provider's terms/privacy fit. The initial service selection assumes a
   small recruitment pilot; it is not approval of paid plans or broad outreach.
3. Set Restrict to Domain to the exact Cloudflare production hostname in
   Formspree; retain provider spam protection. Review the spam inbox regularly.
   Browser checks and honeypot are not a substitute for provider-side controls.
4. Add FORMSPREE_FORM_ID to the Cloudflare **production** environment and
   redeploy main. Validate with a clearly labeled test submission containing
   synthetic contact info. Confirm receipt in the private Formspree inbox and
   notification email, not only the success message on the web page. Delete
   the test record and email when no longer needed.
5. Test invalid fields, missing consent, duplicate clicking, network failure,
   provider rejection and mobile/keyboard operation. A success response is
   provider acceptance, not proof of email delivery; timeout is unconfirmed.
   There is no automatic retry or server-side idempotency.
6. Cloudflare is the selected production host. A synthetic application was
   accepted and observed in the Formspree inbox on 2026-12-18; email delivery
   remains unconfirmed. Before marketing the site, confirm notification
   delivery and the owner’s data handling arrangements.

Official documentation:
- https://developers.cloudflare.com/pages/framework-guides/deploy-anything/
- https://developers.cloudflare.com/pages/configuration/build-configuration/
- https://formspree.io/plans
- https://help.formspree.io/articles/building-your-form/submit-forms-with-javascript-ajax
- https://help.formspree.io/articles/form-and-project-settings/restrict-to-domain

## Development and release workflow

Owner decision (2026-12-18): use the existing Cloudflare Pages project for
both development and production, without buying a custom domain for now.
The branch preview `develop` is the development site; `main` is the production
source. Cloudflare's preview branch control includes only `develop`;
automatic production deployments remain enabled. The preview environment has
no Formspree ID, and the build script independently refuses to inject one on
any non-main branch.

- Land frontend development work on `develop` for review.
- Verify the development alias and review-only form mode (no real data).
- Promote approved changes from `develop` to `main` through a pull request.
  Integrate any main changes into develop as needed; do not overwrite
  unrelated backend work.
- Check production build logs and the live form mode after the release.

Cloudflare preview URLs are public unless access control is separately
configured. Cloudflare applies a no-index response header to previews by
default; this is not authentication. Do not submit real personal data on a
development or preview page.

## GitHub Pages retired

On 2026-12-18 the previous GitHub Pages deployment workflow was manually
disabled and the site was unpublished. The old public URL
`https://chankung9.github.io/smart-balcony-farming/` was observed returning
404. The GitHub repository remains the source of truth; other CI workflows
and the portfolio repository were not changed. Do not re-enable the old
deployment workflow. Its obsolete workflow file is removed by this change.

## Rollback

For development, revert the offending frontend change on `develop` and
verify the resulting Cloudflare preview. For production, roll back to a
known-good Cloudflare production deployment or revert through a reviewed
pull request to `main` and verify the public page and form mode. Do not
restore GitHub Pages as a rollback mechanism.

## Limitations and operations

Live submission requires a configured and verified external Formspree form.
The public landing page remains separate from the management dashboard and
uses only simulated telemetry. The initial plan assumes at most the free
service allowance; verify current limits in the provider dashboard. Check
the Formspree inbox, spam inbox and notification email within the two-day
response window. No application data is written to GitHub, localStorage or
the IoT backend. The browser sends only the form fields, the consent marker
and the honeypot to Formspree; no automatic retry occurs after an ambiguous
response. A managed provider is an external data processor, not a guarantee
of personal-data compliance or email delivery.

To pause real submissions, remove the production form ID and redeploy;
to disable the endpoint immediately, also disable the form in Formspree.
To roll back Cloudflare use a known-good deployment or revert via a PR,
then verify both the served page and the form mode.
