// Sicherheitsabfrage vor gefährlichen Knöpfen
document.addEventListener("submit", (e) => {
  const msg = e.target.dataset.confirm;
  if (msg && !confirm(msg)) e.preventDefault();
});

// Alle 15 s neu laden – aber nicht, während jemand etwas eingibt oder Einstellungen offen hat.
setInterval(() => {
  if (document.hidden) return; // Tab im Hintergrund: nicht neu laden
  const el = document.activeElement;
  const typing = el && (el.tagName === "INPUT" || el.tagName === "SELECT");
  if (!typing && !document.querySelector("details[open]")) location.reload();
}, 15000);
