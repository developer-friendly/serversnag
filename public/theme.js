// Pre-paint theme: stored choice, else the system preference. External (not
// inline) so the CSP needs no 'unsafe-inline' for scripts.
(function () {
  var stored = null;
  try { stored = localStorage.getItem("theme"); } catch (e) { stored = null; }
  var theme = stored === "light" || stored === "dark"
    ? stored
    : window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  document.documentElement.setAttribute("data-theme", theme);
})();
