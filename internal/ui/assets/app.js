/* Athanor UI — small progressive-enhancement layer.
 *
 * Server-rendered HTML is the source of truth. This file only adds live
 * updates, keyboard shortcuts, confirmations, and the command palette. The
 * page works with JavaScript disabled.
 */
(function () {
  "use strict";

  const $ = (sel, root) => (root || document).querySelector(sel);
  const $$ = (sel, root) => Array.from((root || document).querySelectorAll(sel));

  /* ---------- navigation state ---------- */
  function markNav() {
    const path = location.pathname;
    $$("header nav a, .rail nav a").forEach((a) => {
      const href = a.getAttribute("href");
      if (!href || href === "#") return;
      const active =
        href === "/ui"
          ? path === "/ui"
          : path === href || path.startsWith(href + "/");
      if (active) a.setAttribute("aria-current", "page");
      else a.removeAttribute("aria-current");
    });
  }

  /* ---------- toasts ---------- */
  function toast(message, kind) {
    let host = $(".toasts");
    if (!host) {
      host = document.createElement("div");
      host.className = "toasts";
      host.setAttribute("role", "status");
      host.setAttribute("aria-live", "polite");
      host.setAttribute("aria-atomic", "false");
      document.body.appendChild(host);
    }
    const el = document.createElement("div");
    el.className = "toast" + (kind ? " " + kind : "");
    el.textContent = String(message || "");
    host.appendChild(el);
    setTimeout(() => el.remove(), 6000);
  }
  window.athanorToast = toast;

  /* ---------- double-submit guard ---------- */
  // Disable the submitting control once the browser has serialized the form.
  // The deferral matters: disabling it inside the submit handler can drop the
  // button's own name/value from the request.
  document.addEventListener("submit", (ev) => {
    const form = ev.target;
    if (!(form instanceof HTMLFormElement)) return;
    if (form.hasAttribute("data-no-submit-guard")) return;
    const btn = form.querySelector('button[type="submit"], button:not([type])');
    if (!btn) return;
    btn.dataset.submitting = "1";
    setTimeout(() => {
      if (btn.dataset.submitting === "1") btn.disabled = true;
    }, 0);
  });
  window.addEventListener("pageshow", () => {
    $$("button[data-submitting]").forEach((btn) => {
      btn.disabled = false;
      delete btn.dataset.submitting;
    });
  });

  /* ---------- confirmations ---------- */
  document.addEventListener("click", (ev) => {
    const el = ev.target.closest("[data-confirm]");
    if (!el) return;
    if (el.dataset.confirmed === "1") {
      delete el.dataset.confirmed;
      return;
    }
    const message = el.getAttribute("data-confirm") || "Are you sure?";
    const dlg = document.getElementById("confirm");
    if (!dlg || typeof dlg.showModal !== "function") {
      if (window.confirm(message)) {
        el.dataset.confirmed = "1";
        el.click();
      } else {
        ev.preventDefault();
        ev.stopPropagation();
      }
      return;
    }
    ev.preventDefault();
    ev.stopPropagation();
    const text = document.getElementById("confirm-message");
    if (text) text.textContent = message;
    if (dlg.open) dlg.close("cancel");
    dlg.returnValue = "cancel";
    dlg.addEventListener("close", function onClose() {
      dlg.removeEventListener("close", onClose);
      if (dlg.returnValue === "ok") {
        el.dataset.confirmed = "1";
        el.click();
      }
    });
    dlg.showModal();
  });

  /* ---------- history back button in the error shell ---------- */
  document.addEventListener("click", (ev) => {
    const el = ev.target.closest("[data-back]");
    if (!el) return;
    ev.preventDefault();
    history.back();
  });

  /* ---------- copy buttons ---------- */
  document.addEventListener("click", (ev) => {
    const el = ev.target.closest("[data-copy]");
    if (!el) return;
    ev.preventDefault();
    const text = el.getAttribute("data-copy");
    if (!text) return;
    navigator.clipboard.writeText(text).then(
      () => toast("Copied", "ok"),
      () => toast("Copy failed", "bad")
    );
  });

  /* ---------- copy a rendered file block ---------- */
  document.addEventListener("click", (ev) => {
    const el = ev.target.closest("[data-copy-pre]");
    if (!el) return;
    ev.preventDefault();
    const block = el.closest(".file-block");
    const pre = block && block.querySelector("pre");
    if (!pre) return;
    navigator.clipboard.writeText(pre.textContent).then(
      () => toast("Copied", "ok"),
      () => toast("Copy failed", "bad")
    );
  });

  /* ---------- theme picker ---------- */
  $$("[data-theme-form] select").forEach((sel) => {
    sel.addEventListener("change", () => {
      const form = sel.closest("form");
      if (form) form.submit();
    });
  });
  function baseTheme() {
    return document.documentElement.dataset.baseTheme || "monokai";
  }
  $$("[data-theme-preview]").forEach((el) => {
    const theme = el.getAttribute("data-theme-preview");
    el.addEventListener("mouseenter", () => document.documentElement.setAttribute("data-theme", theme));
    el.addEventListener("focus", () => document.documentElement.setAttribute("data-theme", theme));
    el.addEventListener("mouseleave", () => document.documentElement.setAttribute("data-theme", baseTheme()));
    el.addEventListener("blur", () => document.documentElement.setAttribute("data-theme", baseTheme()));
  });

  /* ---------- in-place live cards ---------- */
  // Status panels used to call location.reload() on a timer, which discarded
  // open <details> panels, scroll position, and anything the operator was
  // reading. Poll the same page, swap only the named card's content, and
  // restore any open details by their summary text.
  function wireLiveCards() {
    $$("[data-live-card]").forEach((el) => {
      const key = el.getAttribute("data-live-card");
      const ms = Number(el.getAttribute("data-live-interval")) || 3000;
      let stopped = false;

      const schedule = () => {
        if (!stopped) setTimeout(tick, ms);
      };

      async function tick() {
        if (document.hidden) {
          schedule();
          return;
        }
        try {
          const r = await fetch(window.location.href, {
            cache: "no-store",
            headers: { "HX-Request": "1" },
          });
          if (!r.ok) {
            schedule();
            return;
          }
          const doc = new DOMParser().parseFromString(await r.text(), "text/html");
          const next = Array.from(doc.querySelectorAll("[data-live-card]"))
            .find((n) => n.getAttribute("data-live-card") === key);
          if (!next) {
            // The stage finished and the page moved on. Reload once so the
            // next stage (choose/plan/complete) can render.
            stopped = true;
            window.location.reload();
            return;
          }
          const open = new Set(
            Array.from(el.querySelectorAll("details[open]"))
              .map((d) => (d.querySelector("summary") || {}).textContent || "")
          );
          el.className = next.className;
          el.innerHTML = next.innerHTML;
          el.querySelectorAll("details").forEach((d) => {
            const s = (d.querySelector("summary") || {}).textContent || "";
            if (open.has(s)) d.open = true;
          });
          // Refresh other live text (for example, the depth estimates) without
          // replacing the buttons the operator may be about to click.
          $$("[data-live-text]").forEach((node) => {
            const key = node.getAttribute("data-live-text");
            const fresh = doc.querySelector('[data-live-text="' + key + '"]');
            if (fresh) node.textContent = fresh.textContent;
          });
        } catch (_) {}
        schedule();
      }

      schedule();
    });
  }

  /* ---------- desktop notifications ---------- */
  const notifyBtn = $("#enable-notifications");
  if (notifyBtn) {
    const status = $("#notify-status");
    const render = () => {
      if (!("Notification" in window)) {
        notifyBtn.disabled = true;
        notifyBtn.textContent = "Desktop notifications unavailable";
        return;
      }
      if (Notification.permission === "granted") {
        notifyBtn.textContent = "Desktop notifications enabled";
        notifyBtn.disabled = true;
      } else if (Notification.permission === "denied") {
        notifyBtn.textContent = "Desktop notifications blocked in the browser";
        notifyBtn.disabled = true;
      }
    };
    notifyBtn.addEventListener("click", () => {
      Notification.requestPermission().then(render);
      if (status) status.textContent = "The browser will ask for permission.";
    });
    render();
  }

  /* ---------- dashboard live updates ---------- */
  function wireDashboard() {
    const alertEl = $("#alert-count");
    const reviewEl = $("#review-count");
    if (!alertEl && !reviewEl) return;

    async function refresh() {
      try {
        const r = await fetch("/ui/notifications/count", { cache: "no-store" });
        const c = await r.json();
        if (alertEl) {
          alertEl.textContent = String(c.total || 0);
          alertEl.hidden = !c.total;
        }
        if (reviewEl) {
          reviewEl.textContent = String(c.reviews || 0);
          reviewEl.hidden = !c.reviews;
        }
      } catch (_) {}
    }
    refresh();
    setInterval(refresh, 30000);

    try {
      const es = new EventSource("/ui/events/stream");
      es.addEventListener("event", (e) => {
        let p;
        try {
          p = JSON.parse(e.data);
        } catch (_) {
          return;
        }
        let d;
        try {
          d = JSON.parse(p.data);
        } catch (_) {
          return;
        }
        if (d.event === "transition" && d.to) {
          const el = document.getElementById("phase-" + p.job_id);
          if (el) el.textContent = d.to;
        }
        let title = "";
        let body = "";
        if (d.event === "hitl_request") {
          title = "Approval needed";
          body = (d.type || "") + " (" + (d.severity || "") + ")";
        } else if (d.event === "job_failed") {
          title = "Job failed";
          body = d.error || "a job failed";
        } else if (d.event === "alarm_raised") {
          title = "Athanor alarm";
          body = d.message || "";
        }
        if (title && "Notification" in window && Notification.permission === "granted") {
          try {
            new Notification("Athanor · " + title, { body: String(body).slice(0, 180) });
          } catch (_) {}
        }
        refresh();
      });
      es.onerror = () => {
        es.close();
        setTimeout(wireDashboard, 5000);
      };
    } catch (_) {}
  }

  /* ---------- watch stream ---------- */
  function wireWatch() {
    const root = document.getElementById("watch");
    if (!root) return;
    const jobID = root.getAttribute("data-job");
    if (!jobID) return;
    let lastEvent = Number(root.getAttribute("data-last-event")) || 0;
    const pre = document.getElementById("tokens");
    const MAX_OUTPUT_CHARS = 400000;
    const MAX_EVENTS = 300;
    let outputChars = 0;
    let outputTruncated = false;
    let stick = true;
    if (pre) {
      pre.addEventListener("scroll", () => {
        stick = pre.scrollTop + pre.clientHeight >= pre.scrollHeight - 24;
      });
    }
    function eventLine(p) {
      let d = {};
      try {
        d = JSON.parse(p.data);
      } catch (_) {}
      const label = d.event || p.category || "event";
      const keys = ["phase", "state", "to", "winner", "passed", "score", "reason", "decision", "unit", "iter"];
      const parts = [];
      for (const k of keys) {
        if (d[k] !== undefined && d[k] !== "" && parts.length < 4) parts.push(k + "=" + d[k]);
      }
      const ts = p.ts ? String(p.ts).slice(11, 19) + " " : "";
      return ts + label + (parts.length ? " · " + parts.join(" · ") : "");
    }
    let es;
    let reconnectDelay = 1000;
    function connect() {
      es = new EventSource(
        "/ui/jobs/" + encodeURIComponent(jobID) + "/stream?after=" + encodeURIComponent(lastEvent)
      );
      es.addEventListener("token", (e) => {
        if (!pre) return;
        let t;
        try {
          t = JSON.parse(e.data);
        } catch (_) {
          return;
        }
        if (outputChars >= MAX_OUTPUT_CHARS) {
          if (!outputTruncated) {
            outputTruncated = true;
            const note = document.createElement("div");
            note.className = "muted small";
            note.textContent = "Live output truncated in this view; the finished artifact keeps the full result.";
            pre.parentNode.insertBefore(note, pre);
          }
          return;
        }
        pre.appendChild(document.createTextNode(t));
        outputChars += t.length;
        if (stick) pre.scrollTop = pre.scrollHeight;
      });
      es.addEventListener("event", (e) => {
        let p;
        try {
          p = JSON.parse(e.data);
        } catch (_) {
          return;
        }
        const host = document.getElementById("events");
        if (!host) return;
        const div = document.createElement("div");
        div.className = "ev";
        div.textContent = eventLine(p);
        host.prepend(div);
        if (p.id && Number(p.id) > lastEvent) lastEvent = Number(p.id);
        while (host.childElementCount > MAX_EVENTS) host.lastElementChild.remove();
      });
      es.onerror = () => {
        es.close();
        const s = document.getElementById("stream-state");
        if (s) s.textContent = "reconnecting…";
        // Reconnect with the newest event we have seen. The server accepts
        // ?after=, so events written during the gap are delivered instead of
        // silently skipped.
        setTimeout(() => {
          reconnectDelay = Math.min(reconnectDelay * 2, 15000);
          connect();
        }, reconnectDelay);
      };
      es.onopen = () => {
        reconnectDelay = 1000;
        const s = document.getElementById("stream-state");
        if (s) s.textContent = "live";
      };
    }
    connect();
  }

  /* ---------- command palette ---------- */
  function wirePalette() {
    const box = document.getElementById("palette");
    if (!box) return;
    const input = $("#palette-input", box);
    const results = $("#palette-results", box);
    let items = [];
    let active = 0;
    let lastFocus = null;
    let searchSeq = 0;
    let debounce = null;

    function close() {
      box.classList.remove("open");
      box.setAttribute("aria-hidden", "true");
      if (lastFocus && typeof lastFocus.focus === "function") lastFocus.focus();
    }
    function open() {
      lastFocus = document.activeElement;
      box.classList.add("open");
      box.setAttribute("aria-hidden", "false");
      if (input) {
        input.value = "";
        input.focus();
      }
      search("");
    }
    function render() {
      if (!results) return;
      results.innerHTML = "";
      items.forEach((it, i) => {
        const a = document.createElement("a");
        a.href = it.url;
        a.id = "palette-item-" + i;
        a.setAttribute("role", "option");
        a.setAttribute("aria-selected", i === active ? "true" : "false");
        a.className = i === active ? "active" : "";
        const label = document.createElement("span");
        label.textContent = it.label;
        const kind = document.createElement("span");
        kind.className = "kind";
        kind.textContent = it.kind || "";
        a.appendChild(label);
        a.appendChild(kind);
        results.appendChild(a);
      });
      if (input) {
        input.setAttribute("aria-activedescendant", items.length ? "palette-item-" + active : "");
      }
    }
    async function search(q) {
      const seq = ++searchSeq;
      try {
        const r = await fetch("/ui/search?format=json&q=" + encodeURIComponent(q || ""), {
          headers: { Accept: "application/json" },
        });
        const body = await r.json();
        if (seq !== searchSeq) return; // a newer keystroke already answered
        items = body.results || [];
        active = 0;
        render();
      } catch (_) {
        if (seq !== searchSeq) return;
        items = [];
        render();
      }
    }
    document.addEventListener("keydown", (e) => {
      const mod = e.metaKey || e.ctrlKey;
      if (mod && e.key.toLowerCase() === "k") {
        e.preventDefault();
        open();
      } else if (e.key === "Escape" && box.classList.contains("open")) {
        close();
      } else if (e.key === "Tab" && box.classList.contains("open")) {
        const focusables = [input].concat($$("a", results || box)).filter(Boolean);
        if (!focusables.length) return;
        const first = focusables[0];
        const last = focusables[focusables.length - 1];
        if (e.shiftKey && document.activeElement === first) {
          e.preventDefault();
          last.focus();
        } else if (!e.shiftKey && document.activeElement === last) {
          e.preventDefault();
          first.focus();
        }
      }
    });
    box.addEventListener("click", (e) => {
      if (e.target === box) close();
    });
    if (input) {
      input.addEventListener("input", () => {
        clearTimeout(debounce);
        debounce = setTimeout(() => search(input.value), 120);
      });
      input.addEventListener("keydown", (e) => {
        if (e.key === "ArrowDown") {
          e.preventDefault();
          active = Math.min(items.length - 1, active + 1);
          render();
        } else if (e.key === "ArrowUp") {
          e.preventDefault();
          active = Math.max(0, active - 1);
          render();
        } else if (e.key === "Enter" && items[active]) {
          location.href = items[active].url;
        }
      });
    }
    $$("[data-palette-open]").forEach((b) => b.addEventListener("click", open));
  }

  /* ---------- HTMX errors ---------- */
  document.addEventListener("htmx:responseError", (e) => {
    const xhr = e.detail && e.detail.xhr;
    toast("Request failed" + (xhr ? " (" + xhr.status + ")" : ""), "bad");
  });
  document.addEventListener("htmx:sendError", () => toast("Network error", "bad"));

  /* ---------- submit-once forms ---------- */
  function wireSubmitOnce() {
    $$("form[data-submit-once]").forEach((form) => {
      if (form.dataset.submitOnceReady) return;
      form.dataset.submitOnceReady = "1";
      form.addEventListener("submit", (e) => {
        const btn = e.submitter;
        if (!btn || !btn.dataset.busyLabel) return;
        if (form.dataset.submitting === "1") {
          e.preventDefault();
          return;
        }
        form.dataset.submitting = "1";
        btn.dataset.originalLabel = btn.textContent;
        btn.textContent = btn.dataset.busyLabel;
        btn.classList.add("is-busy");
        window.addEventListener("pageshow", () => {
          delete form.dataset.submitting;
          btn.textContent = btn.dataset.originalLabel || btn.textContent;
          btn.classList.remove("is-busy");
        }, { once: true });
      });
    });
  }

  /* ---------- field refinement ---------- */
  function refineProjectID() {
    const m = location.pathname.match(/^\/ui\/projects\/([^/]+)/);
    return m && m[1] !== "new" ? decodeURIComponent(m[1]) : "";
  }

  let refineModelsPromise = null;
  function loadRefineModels() {
    if (!refineModelsPromise) {
      refineModelsPromise = fetch("/ui/assist/models")
        .then((r) => (r.ok ? r.json() : { models: [] }))
        .then((d) => ({
          models: Array.isArray(d.models) ? d.models : [],
          auto: d && d.auto && d.auto.model ? d.auto : null,
        }))
        .catch(() => ({ models: [], auto: null }));
    }
    return refineModelsPromise;
  }

  function savedRefineModel() {
    try { return localStorage.getItem("athanor.refineModel") || ""; } catch (_) { return ""; }
  }

  function refineContext(field) {
    const context = {};
    const form = field.closest("form");
    if (!form) return context;
    form.querySelectorAll("input, textarea, select").forEach((el) => {
      if (el === field || !el.name || el.type === "password" || el.type === "file") return;
      const value = String(el.value || "").trim();
      if (value) context[el.name] = value.slice(0, 2000);
    });
    return context;
  }

  function wireRefiners() {
    $$("[data-refine-field]").forEach((field) => {
      if (field.dataset.refineReady) return;
      field.dataset.refineReady = "1";
      const wrap = document.createElement("div");
      wrap.className = "refine-wrap";
      field.parentNode.insertBefore(wrap, field);
      wrap.appendChild(field);

      const bar = document.createElement("div");
      bar.className = "refine-bar";      const wand = document.createElement("button");
      wand.type = "button";
      wand.className = "refine-btn";
      wand.title = "Refine this field for Athanor";
      wand.setAttribute("aria-label", "Refine this field");
      wand.textContent = "✨";
      const revert = document.createElement("button");
      revert.type = "button";
      revert.className = "refine-btn secondary";
      revert.textContent = "Revert";
      revert.disabled = true;
      const modelSelect = document.createElement("select");
      modelSelect.className = "refine-model";
      modelSelect.setAttribute("aria-label", "Refinement model");
      modelSelect.title = "Model used for field refinement";
      const auto = document.createElement("option");
      auto.value = "";
      auto.textContent = "Auto model";
      modelSelect.append(auto);
      modelSelect.addEventListener("change", () => {
        try {
          if (modelSelect.value) localStorage.setItem("athanor.refineModel", modelSelect.value);
          else localStorage.removeItem("athanor.refineModel");
        } catch (_) { /* storage unavailable */ }
      });
      bar.append(wand, revert, modelSelect);
      loadRefineModels().then((data) => {
        const names = data.models || [];
        if (data.auto) {
          // The label carries the resolved model so Auto is never a mystery.
          auto.textContent = data.auto.label + (data.auto.reason ? " (" + data.auto.reason + ")" : "");
        } else {
          auto.textContent = "Auto model";
        }
        names.forEach((name) => {
          const o = document.createElement("option");
          o.value = name;
          o.textContent = name;
          modelSelect.append(o);
        });
        const saved = savedRefineModel();
        if (saved && names.includes(saved)) {
          modelSelect.value = saved;
        } else if (saved) {
          modelSelect.value = "";
          try { localStorage.removeItem("athanor.refineModel"); } catch (_) { /* ignore */ }
        }
        if (!names.length && !data.auto) modelSelect.hidden = true;
      });

      const status = document.createElement("div");
      status.className = "refine-status";
      status.setAttribute("aria-live", "polite");
      const questions = document.createElement("div");
      questions.className = "refine-questions";
      questions.hidden = true;
      wrap.insertBefore(bar, field);
      wrap.append(status, questions);

      let original = null;
      let origin = null;
      let pass = 0;
      let assumptions = [];
      let idealized = false;
      let applying = false;

      field.addEventListener("input", () => {
        if (applying) return;
        pass = 0;
        assumptions = [];
        idealized = false;
        origin = field.value;
      });

      wand.addEventListener("click", async () => {
        if (idealized) {
          status.className = "refine-status ok";
          status.textContent = "✓ Idealized — text unchanged. Edit the field to refine again.";
          return;
        }
        const text = String(field.value || "").trim();
        questions.hidden = true;
        questions.replaceChildren();
        if (original === null) original = field.value;
        if (origin === null) origin = field.value;
        const nextPass = pass + 1;
        wand.disabled = true;
        status.className = "refine-status";
        status.textContent = "Refining… pass " + nextPass;
        try {
          const resp = await fetch("/ui/assist", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              field: field.dataset.refineField,
              text,
              mode: field.dataset.refineMode || "improve",
              model: modelSelect.value,
              project_id: refineProjectID(),
              context: refineContext(field),
              pass: nextPass,
              origin: origin,
              prior_assumptions: assumptions,
            }),
          });
          const data = await resp.json().catch(() => ({}));
          if (!resp.ok) throw new Error(data.error || "Request failed (" + resp.status + ")");
          if (data.needs_clarification) {
            const title = document.createElement("b");
            title.textContent = "Athanor needs a bit more:";
            const list = document.createElement("ul");
            (data.questions || []).forEach((q) => {
              const li = document.createElement("li");
              li.textContent = q;
              list.appendChild(li);
            });
            const hint = document.createElement("p");
            hint.className = "muted small";
            hint.textContent = "Answer in the field, then press ✨ again.";
            questions.replaceChildren(title, list, hint);
            questions.hidden = false;
            const why = (data.notes || []).join(" · ");
            status.textContent = why || "Needs clarification — answer the questions, then refine again.";
            status.classList.add("warn");
            field.focus();
            toast("Athanor needs a bit more — see the questions.");
            return;
          }
          if (!data.text) throw new Error("The model returned an empty suggestion");
          const resultPass = data.pass || nextPass;
          if (data.unchanged || String(field.value) === String(data.text)) {
            pass = resultPass;
            idealized = true;
            const why = (data.notes || []).join(" · ");
            status.textContent = why ? "✓ " + why : "✓ Idealized — text unchanged.";
            status.classList.add("ok");
            toast("Idealized — text unchanged.");
            return;
          }
          applying = true;
          field.value = data.text;
          field.dispatchEvent(new Event("input", { bubbles: true }));
          field.dispatchEvent(new Event("change", { bubbles: true }));
          applying = false;
          pass = resultPass;
          assumptions = assumptions.concat(data.added_assumptions || []);
          idealized = false;
          revert.disabled = false;
          const notes = []
            .concat(data.notes || [])
            .concat((data.added_assumptions || []).map((x) => "assumption: " + x));
          const ofMax = data.max_pass ? " of " + data.max_pass : "";
          const next = data.max_pass && pass >= data.max_pass
            ? " Refinement limit reached; edit the field to continue."
            : " Press ✨ again for a deeper pass.";
          status.textContent = (notes.length ? notes.join(" · ") : "Refined.") + " (pass " + pass + ofMax + ")" + next;
          status.classList.add("ok");
          toast("Field refined — pass " + pass + ". Review it, or revert.");
        } catch (err) {
          status.textContent = err.message || "Refinement failed";
          status.classList.add("bad");
        } finally {
          wand.disabled = false;
        }
      });

      revert.addEventListener("click", () => {
        if (original === null) return;
        applying = true;
        field.value = original;
        field.dispatchEvent(new Event("input", { bubbles: true }));
        field.dispatchEvent(new Event("change", { bubbles: true }));
        applying = false;
        original = null;
        origin = null;
        pass = 0;
        assumptions = [];
        idealized = false;
        revert.disabled = true;
        questions.hidden = true;
        questions.replaceChildren();
        status.className = "refine-status";
        status.textContent = "Reverted to your original text.";
      });
    });
  }

  /* ---------- list editors (limits) ---------- */
  function listStatus(editor, msg, cls) {
    const status = editor.querySelector("[data-list-status]");
    if (!status) return;
    status.textContent = msg || "";
    status.className = "list-status" + (cls ? " " + cls : "");
  }

  function listRow(name, refineField, value, label) {
    const row = document.createElement("div");
    row.className = "list-row";
    const input = document.createElement("input");
    input.type = "text";
    input.name = name;
    input.value = value;
    input.setAttribute("data-refine-field", refineField);
    input.setAttribute("aria-label", label);
    const del = document.createElement("button");
    del.type = "button";
    del.className = "icon-btn";
    del.dataset.listDelete = "";
    del.setAttribute("aria-label", "Remove " + label);
    del.textContent = "×";
    row.append(input, del);
    return { row, input };
  }

  function addListValue(editor, value) {
    const name = editor.dataset.listName;
    const refineField = editor.dataset.refineField;
    const rows = editor.querySelector("[data-list-rows]");
    const label = (rows && rows.dataset.label) || "limit";
    const { row, input } = listRow(name, refineField, value, label);
    rows.append(row);
    wireRefiners();
    input.focus();
    return input;
  }

  function wireListEditors() {
    $$("[data-list-editor]").forEach((editor) => {
      if (editor.dataset.listReady) return;
      editor.dataset.listReady = "1";
      const name = editor.dataset.listName;
      const refineField = editor.dataset.refineField;
      const max = parseInt(editor.dataset.max || "20", 10);
      const rows = editor.querySelector("[data-list-rows]");
      const draft = editor.querySelector("[data-list-draft]");
      const check = editor.querySelector("[data-list-check]");
      const addAnyway = editor.querySelector("[data-list-add-anyway]");
      if (!rows || !draft || !check) return;
      rows.dataset.label = editor.querySelector("legend")?.textContent?.toLowerCase() || "item";

      editor.addEventListener("click", (e) => {
        const del = e.target.closest("[data-list-delete]");
        if (!del) return;
        const row = del.closest(".list-row");
        if (row) row.remove();
        listStatus(editor, "Removed.", "ok");
        draft.focus();
      });

      const addDraft = (value, msg) => {
        addListValue(editor, value);
        draft.value = "";
        if (addAnyway) addAnyway.hidden = true;
        listStatus(editor, msg || "Added.", "ok");
      };

      const addDraftWithoutCheck = () => {
        const value = draft.value.trim();
        if (!value) {
          listStatus(editor, "Type a limit first.", "bad");
          draft.focus();
          return;
        }
        addDraft(value, "Added without a model check.");
      };
      if (addAnyway) addAnyway.addEventListener("click", addDraftWithoutCheck);

      const checkAndAdd = async () => {
        const value = draft.value.trim();
        if (!value) {
          listStatus(editor, "Type a limit first.", "bad");
          draft.focus();
          return;
        }
        if (rows.querySelectorAll(".list-row").length >= max) {
          listStatus(editor, "At the " + max + "-item maximum.", "bad");
          return;
        }
        const siblings = Array.from(rows.querySelectorAll("input[name='" + name + "']"))
          .map((i) => i.value.trim())
          .filter(Boolean)
          .join("\n");
        check.disabled = true;
        if (addAnyway) addAnyway.hidden = true;
        listStatus(editor, "Checking…");
        try {
          const resp = await fetch("/ui/assist", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              field: refineField,
              text: value,
              mode: "check",
              model: savedRefineModel(),
              project_id: refineProjectID(),
              context: { limits: siblings },
            }),
          });
          const data = await resp.json().catch(() => ({}));
          if (!resp.ok) throw new Error(data.error || "Check failed (" + resp.status + ")");
          if (data.needs_clarification) {
            const questions = (data.questions || []).join(" ");
            const notes = (data.notes || []).join(" · ");
            listStatus(editor, (notes || "That limit is not concrete or adherable.") + (questions ? " " + questions : ""), "bad");
            return;
          }
          addDraft((data.text || value).trim(), "Checked and added.");
        } catch (err) {
          listStatus(editor, (err.message || "Check failed") + " You can add it without a check.", "bad");
          if (addAnyway) addAnyway.hidden = false;
        } finally {
          check.disabled = false;
        }
      };

      check.addEventListener("click", checkAndAdd);
      draft.addEventListener("keydown", (e) => {
        if (e.key === "Enter") {
          e.preventDefault();
          checkAndAdd();
        }
      });
    });
  }

  /* ---------- source URL list ---------- */
  function validSourceURL(value) {
    if (!value.includes("://")) {
      // A declared local source path under the source root.
      const clean = value.replace(/\\/g, "/");
      return clean !== "" && !clean.includes(":") && !clean.startsWith("/") && !clean.split("/").includes("..") && !/\s/.test(clean);
    }
    try {
      const u = new URL(value);
      return (u.protocol === "http:" || u.protocol === "https:") && u.hostname && !u.username && !u.password;
    } catch (_) { return false; }
  }

  function sourceStatus(editor, msg, cls) {
    const status = editor.querySelector("[data-source-status]");
    if (!status) return;
    status.textContent = msg || "";
    status.className = "list-status" + (cls ? " " + cls : "");
  }

  function sourceRow(value) {
    const row = document.createElement("div");
    row.className = "list-row source-row";
    const input = document.createElement("input");
    input.type = "text";
    input.name = "sources";
    input.value = value;
    input.setAttribute("aria-label", "Source URL");
    const check = document.createElement("span");
    check.className = "pill ok";
    check.textContent = "valid";
    const del = document.createElement("button");
    del.type = "button";
    del.className = "icon-btn";
    del.dataset.sourceDelete = "";
    del.setAttribute("aria-label", "Remove source");
    del.textContent = "×";
    row.append(input, check, del);
    return row;
  }

  function wireSourceEditors() {
    $$("[data-source-editor]").forEach((editor) => {
      if (editor.dataset.sourceReady) return;
      editor.dataset.sourceReady = "1";
      const rows = editor.querySelector("[data-source-rows]");
      const draft = editor.querySelector("[data-source-draft]");
      const add = editor.querySelector("[data-source-add]");
      if (!rows || !draft || !add) return;

      editor.addEventListener("click", (e) => {
        const del = e.target.closest("[data-source-delete]");
        if (del) {
          const row = del.closest(".list-row");
          if (row) row.remove();
          sourceStatus(editor, "Removed.", "ok");
          draft.focus();
        }
      });

      const addSource = () => {
        const value = draft.value.trim();
        if (!value) {
          sourceStatus(editor, "Type a URL first.", "bad");
          draft.focus();
          return;
        }
        if (!validSourceURL(value)) {
          sourceStatus(editor, "Enter a valid http or https URL with a host; no credentials.", "bad");
          draft.focus();
          return;
        }
        const duplicate = Array.from(rows.querySelectorAll("input[name='sources']"))
          .some((i) => i.value.trim().toLowerCase() === value.toLowerCase());
        if (duplicate) {
          sourceStatus(editor, "That source is already listed.", "bad");
          return;
        }
        rows.append(sourceRow(value));
        draft.value = "";
        sourceStatus(editor, "Added. Access is checked when the form is saved.", "ok");
        draft.focus();
      };
      add.addEventListener("click", addSource);
      draft.addEventListener("keydown", (e) => {
        if (e.key === "Enter") {
          e.preventDefault();
          addSource();
        }
      });
    });
  }

  /* ---------- boot ---------- */
  function boot() {
    markNav();
    wireDashboard();
    wireWatch();
    wirePalette();
    wireSubmitOnce();
    wireRefiners();
    wireListEditors();
    wireSourceEditors();
    wireLiveCards();
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", boot);
  else boot();
})();
