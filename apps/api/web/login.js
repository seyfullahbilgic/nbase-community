"use strict";
(() => {
  const byID = id => document.getElementById(id);
  byID("toggleLoginPassword").addEventListener("click", () => {
    const input = byID("platformPassword"), show = input.type === "password";
    input.type = show ? "text" : "password";
    byID("toggleLoginPassword").textContent = show ? "Gizle" : "Göster";
    byID("toggleLoginPassword").setAttribute("aria-label", show ? "Parolayı gizle" : "Parolayı göster");
    byID("toggleLoginPassword").setAttribute("aria-pressed", String(show));
  });
  new MutationObserver(() => {
    if (byID("login").classList.contains("hidden")) return;
    byID("platformPassword").type = "password";
    byID("toggleLoginPassword").textContent = "Göster";
    byID("toggleLoginPassword").setAttribute("aria-label", "Parolayı göster");
    byID("toggleLoginPassword").setAttribute("aria-pressed", "false");
  }).observe(byID("login"), {attributes:true,attributeFilter:["class"]});
})();
