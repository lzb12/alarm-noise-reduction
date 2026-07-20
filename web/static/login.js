(() => {
  const TOKEN_KEY = "saa_token";
  if (localStorage.getItem(TOKEN_KEY)) {
    location.replace("/");
    return;
  }

  const form = document.getElementById("loginForm");
  const errEl = document.getElementById("loginError");
  const btn = document.getElementById("loginSubmit");
  const btnText = btn?.querySelector(".login-submit-text");

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    errEl.hidden = true;
    btn.disabled = true;
    if (btnText) btnText.textContent = "登录中…";
    try {
      const res = await fetch("/api/v1/auth/login", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          username: document.getElementById("username").value.trim(),
          password: document.getElementById("password").value,
        }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || "登录失败");
      localStorage.setItem(TOKEN_KEY, data.token);
      if (btnText) btnText.textContent = "进入中…";
      location.replace("/");
    } catch (err) {
      errEl.textContent = err.message || "登录失败";
      errEl.hidden = false;
      btn.disabled = false;
      if (btnText) btnText.textContent = "登录";
    }
  });
})();
