# Partner recruitment landing page

This standalone, Thai-language page invites agricultural partners to discuss
potential collaboration. It is based on the approved V1.18 HTML. Its farm
dashboard uses simulated data only; it is not connected to the management
dashboard or IoT infrastructure. The application form is **review only**:
it neither sends nor stores the entered information. The two-day response
commitment applies after an application is received, but this page currently
provides no submission mechanism.

## Files and local development

- `index.html`: page content and SVG network overlay.
- `assets/css/style.css`: layout, responsive rules, and animation styling.
- `assets/js/main.js`: navigation, form preview, and scroll effects.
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

## GitHub Pages

The `Deploy partner landing page` workflow runs on changes to this directory
or the workflow on `main`, and can also be started with `workflow_dispatch`
on `main`. It stages only `index.html` and `assets/`; this README and the rest
of the repository are not published. It uses GitHub's Pages artifact and
deployment actions with a `github-pages` environment.

An administrator must first verify that enabling Pages will not replace an
existing deployment, then select **GitHub Actions** as the Pages source in
repository settings. The public URL,
`https://chankung9.github.io/smart-balcony-farming/`, returned HTTP 200 after
the initial deployment on 2026-12-12. Verify it again after each deployment.

For manual deployment, run the workflow from the Actions tab with `main`
selected. Check the deployment job and the actual public URL. A dispatch from
another branch does not deploy.

## Rollback

Revert the offending landing-page commit through the normal pull-request and
branch-protection process, merge the revert to `main`, and monitor the
resulting Pages workflow. Confirm the public URL serves the restored version.
If the workflow itself must be reverted, confirm Pages settings and trigger an
appropriate approved deployment; do not replace an unrelated Pages site.

## Limitations and future integration

The form only previews data in the current page; refreshing or resetting
clears it. Do not enter sensitive information into a shared device. There is
no application delivery, persistence, or response workflow. Any future backend
integration requires a separate privacy, consent, security, and retention
design and must not imply submission until it actually works.
