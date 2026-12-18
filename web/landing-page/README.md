# Partner recruitment landing page

This standalone, Thai-language page invites agricultural partners to discuss
potential collaboration. It is based on the approved V1.18 HTML. Its farm
dashboard uses simulated data only; it is not connected to the management
dashboard or IoT infrastructure. The application form supports real submissions through Formspree when a public
form ID is configured in the production Cloudflare Pages build. Without the
ID, including GitHub Pages and non-main previews, it remains **review only**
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

The production Cloudflare Pages project is linked to
`chankung9/smart-balcony-farming` (the portfolio project is separate).
Production URL: https://smart-balcony-farming.pages.dev/.
Use these settings:

| Setting | Value |
| --- | --- |
| Framework preset | None |
| Production branch | main |
| Root directory | web/landing-page |
| Build command | sh build-cloudflare.sh |
| Build output directory | dist |
| Production environment variable | FORMSPREE_FORM_ID (public ID only, not the full URL) |

The build copies **only** index.html and assets into dist. No backend, npm
dependencies, or database are deployed. The production form is disabled when
the variable is absent and branch previews remain review-only even if the ID
is configured. The generated ID is public, not a secret; never commit an API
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
6. Cloudflare is the selected production host; GitHub Pages is retained for
   public development/review only. The synthetic production submission was
   received in Formspree on 2026-12-18; notification email delivery still
   requires confirmation. No custom domain has been purchased.

Official documentation:
- https://developers.cloudflare.com/pages/framework-guides/deploy-anything/
- https://developers.cloudflare.com/pages/configuration/build-configuration/
- https://formspree.io/plans
- https://help.formspree.io/articles/building-your-form/submit-forms-with-javascript-ajax
- https://help.formspree.io/articles/form-and-project-settings/restrict-to-domain

## GitHub Pages (development environment)

The public development/review URL is
[GitHub Pages](https://chankung9.github.io/smart-balcony-farming/).
Frontend changes should be reviewed in `develop` first and promoted to
`main` through a pull request when approved for production. Do not use this
branch convention to change the existing backend and IoT release processes.

The `Deploy partner landing page` workflow triggers on changes to the landing
page or workflow on `develop`. Manual dispatch must also select `develop`.
Both build and deployment jobs explicitly require that branch. The workflow
stages only index.html/assets with an empty form ID, adds a development
page title and a noindex/nofollow directive, and verifies those safeguards
before uploading the artifact. This is a public test website, not a private
environment; the search indexing directive is not access control. Never
enter real applicant information there.

Keep GitHub Pages configured to use GitHub Actions; its `github-pages`
deployment environment must permit only `develop`. Verify the Actions job
and the published URL after each development deployment. The production
URL is [Cloudflare Pages](https://smart-balcony-farming.pages.dev/), built from
`main`; no custom domain is required. Cloudflare branch previews remain
review-only if enabled.

## Rollback

For development, revert the offending change on `develop` through a
reviewed pull request, then confirm the resulting GitHub Pages deployment.
For production, revert the offending change on `main` through a reviewed
pull request or restore a known-good Cloudflare deployment. Verify the
served page and form mode independently. Do not replace an unrelated Pages
site.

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
