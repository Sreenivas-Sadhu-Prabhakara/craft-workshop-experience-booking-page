/* The studio's side of the booking book. No dependencies. Everything comes from
   /api on this same address. Amounts arrive as whole paise or centavos, and
   prices, balances and results are worked out in Go. */
(function () {
  "use strict";

  var S = null;            // the last state from the tool
  var current = "";        // class being looked at, or "" for the list
  var editing = null;      // workshop being edited: null, "new" or an id
  var onForm = null;       // the workshop form now on screen, so a refresh does not wipe it
  var unfolded = {};       // which folds are open, so a refresh does not shut them
  var draft = null;        // booking form values read from a pasted request

  // ---------- small helpers ----------

  function $(id) { return document.getElementById(id); }

  // h("p", {class: "x", onclick: f}, "text", node, [nodes]) builds an element.
  // Text always goes in as text, never as markup.
  function h(tag, attrs) {
    var el = document.createElement(tag);
    Object.keys(attrs || {}).forEach(function (k) {
      var v = attrs[k];
      if (v === false || v === null || v === undefined) { return; }
      if (k.slice(0, 2) === "on") { el.addEventListener(k.slice(2), v); }
      else if (k === "value") { el.value = v; }
      else if (k === "checked") { el.checked = v; }
      else { el.setAttribute(k, v === true ? "" : v); }
    });
    Array.prototype.slice.call(arguments, 2).flat(3).forEach(function (c) {
      if (c !== null && c !== undefined && c !== false && c !== "") { el.append(c); }
    });
    return el;
  }

  function show(id) {
    var el = $(id), rest = Array.prototype.slice.call(arguments, 1).flat(3).filter(Boolean);
    el.replaceChildren.apply(el, rest);
  }

  function money(minor) {
    var ph = S.settings.market === "PH", n = Math.abs(minor), cents = n % 100;
    return (minor < 0 ? "-" : "") + (ph ? "₱" : "₹") + ((n - cents) / 100).toLocaleString(ph ? "en-PH" : "en-IN") +
      (cents ? "." + (cents < 10 ? "0" : "") + cents : "");
  }
  // The same amount as it would be typed into a box.
  function typed(minor) {
    if (!minor) { return ""; }
    var cents = minor % 100;
    return String((minor - cents) / 100) + (cents ? "." + (cents < 10 ? "0" : "") + cents : "");
  }
  function milli(n) { return String(n / 1000); }
  // Today on this computer's clock, read at the moment it is asked for.
  function todayHere() { return new Date().toLocaleDateString("sv"); }
  function count(n, one, many) { return n + " " + (n === 1 ? one : many || one + "s"); }

  function flash(text, bad) {
    var el = $("flash");
    el.textContent = text;
    el.hidden = !text;
    el.setAttribute("data-level", bad ? "bad" : "ok");
    if (text) { el.scrollIntoView({ block: "nearest" }); }
  }

  function send(path, body) {
    return fetch(path, body === undefined ? {} : { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) })
      .then(function (r) { return r.json().then(function (data) { return { ok: r.ok, data: data }; }); })
      .catch(function () { throw new Error("The tool is not answering. Is it still running? Nothing was saved."); });
  }

  // change asks the tool to do something. When the tool has a question, the
  // maker answers it and the same request goes again with that answer.
  function change(name, op, done, yes) {
    yes = yes || [];
    return send("api/do/" + name, { op: op, yes: yes }).then(function (r) {
      if (r.ok) {
        S = r.data;
        draw();
        flash(typeof done === "function" ? done() || "" : done || "Saved.");
        return true;
      }
      if (r.data.confirm && window.confirm(r.data.error)) {
        return change(name, op, done, yes.concat(r.data.confirm));
      }
      flash(r.data.confirm ? "Nothing was changed." : "Not saved: " + r.data.error, true);
      return false;
    }).catch(function (e) { flash(e.message, true); return false; });
  }

  var serial = 0;
  function field(label, input, hint) {
    input.id = input.id || "f" + (++serial);
    return h("div", { class: "field" }, h("label", { for: input.id }, label, hint ? h("span", { class: "hint" }, " " + hint) : null), input);
  }
  function input(name, value, attrs) { return h("input", Object.assign({ name: name, type: "text", value: value === undefined ? "" : value, autocomplete: "off" }, attrs)); }
  function select(name, value, options) {
    var el = h("select", { name: name }, options.map(function (o) { return h("option", { value: o[0] }, o[1]); }));
    el.value = value;
    return el;
  }
  function tick(name, checked, label) {
    var box = h("input", { type: "checkbox", name: name, checked: checked });
    return h("label", { class: "check" }, box, h("span", {}, label));
  }
  function button(label, onclick, kind) { return h("button", { type: "button", class: "btn small " + (kind || "ghost"), onclick: onclick }, label); }
  function form(onsubmit, submitLabel) {
    var f = h("form", { autocomplete: "off", novalidate: true, onsubmit: function (ev) { ev.preventDefault(); onsubmit(f.elements, f); } },
      Array.prototype.slice.call(arguments, 2),
      submitLabel ? h("div", { class: "btnrow" }, h("button", { type: "submit", class: "btn primary" }, submitLabel)) : null);
    return f;
  }
  function fold(key, label) {
    return h("details", { class: "fold", "data-key": key, open: !!unfolded[key], ontoggle: function (ev) { unfolded[key] = ev.target.open; } },
      h("summary", {}, label), h("div", {}, Array.prototype.slice.call(arguments, 2)));
  }
  function whole(v) { return /^\s*\d+\s*$/.test(v) ? parseInt(v, 10) : 0; }
  function card() { return h("section", { class: "card" }, Array.prototype.slice.call(arguments)); }
  function chip(text, kind) { return h("span", { class: "chip " + (kind || "") }, text); }

  // ---------- classes: list ----------

  function sessionRows(sessions) {
    var box = h("div", {});
    function add(s) {
      var row = h("div", { class: "session" },
        field("Date", h("input", { type: "date", name: "date", value: s.date })),
        field("Starts", h("input", { type: "time", name: "start", value: s.start })),
        field("Ends", h("input", { type: "time", name: "end", value: s.end })),
        button("Remove", function () { if (box.children.length > 1) { row.remove(); } }));
      box.append(row);
    }
    sessions.forEach(add);
    return {
      el: h("div", {}, box, button("Add another session", function () {
        var last = box.lastElementChild, v = function (n) { return last.querySelector("[name=" + n + "]").value; };
        add({ date: "", start: v("start"), end: v("end") });
      })),
      read: function () {
        return Array.from(box.children).map(function (r) {
          var v = function (n) { return r.querySelector("[name=" + n + "]").value; };
          return { date: v("date"), start: v("start"), end: v("end") };
        });
      }
    };
  }

  function publishForm() {
    var live = S.workshops.filter(function (w) { return !w.archived; });
    if (!live.length) {
      return card(h("h2", {}, "Start here"),
        h("ol", {}, h("li", {}, "Fill in Settings: your studio name, and how guests pay you."), h("li", {}, "Add a workshop under Workshops and prices. It works out the price from your materials."), h("li", {}, "Come back here and publish a class with its dates.")),
        h("div", { class: "btnrow" }, h("button", { type: "button", class: "btn primary", onclick: function () { go(S.settings.studio ? "workshops" : "settings"); } }, S.settings.studio ? "Add a workshop" : "Open Settings")));
    }
    var rows = sessionRows([{ date: "", start: "", end: "" }]);
    var pick = select("workshop", "", [["", "Choose a workshop"]].concat(live.map(function (w) { return [w.id, w.title + ", " + money(w.pricing.priceMinor)]; })));
    var cap = input("cap", "", { type: "number", min: 1, inputmode: "numeric" });
    pick.addEventListener("change", function () {
      var w = live.find(function (x) { return x.id === pick.value; });
      cap.value = w ? w.cap : "";
    });
    return card(fold("publish", "Publish a class",
      form(function (f) {
        change("class/add", { workshopId: f.workshop.value, sessions: rows.read(), venue: f.venue.value, cap: whole(f.cap.value), listed: f.listed.checked },
          function () { unfolded.publish = false; draw(); return "Class published."; });
      }, "Publish this class",
        h("div", { class: "grid" }, field("Workshop", pick), field("Places", cap, "largest group for this class"), field("Where", input("venue", "", { placeholder: "Studio address or landmark" }))),
        h("p", { class: "hint" }, "Several sessions make one class: one booking and one price cover them all. For the same class on different days, publish it once per day."),
        rows.el, h("div", { class: "field" }), tick("listed", true, "Show it on my booking page"))));
  }

  function pasteBox() {
    return card(fold("paste", "Paste a request from your booking page",
      form(function (f) {
        send("api/request", { text: f.text.value }).then(function (r) {
          if (!r.ok) { flash(r.data.error, true); return; }
          draft = r.data;
          current = draft.classId;
          unfolded["add" + current] = true;
          draw();
          flash(draft.warning || "Request read. Check it below, then add the booking. Nothing is booked yet.", !!draft.warning);
        }).catch(function (e) { flash(e.message, true); });
      }, "Read the request", field("The guest's message", h("textarea", { name: "text", rows: 6 })))));
  }

  function runChips(r) {
    if (r.cancelled) { return chip("cancelled", "bad"); }
    if (r.finished) { return chip("over"); }
    return [r.free === 0 ? chip("full", "good") : chip(count(r.free, "place") + " left"), r.started ? chip("started") : null, r.listed ? null : chip("not on the page")];
  }

  function runCard(r) {
    return h("div", { class: "item" + (r.cancelled || r.finished ? " gone" : "") },
      h("div", { class: "top" }, h("h3", {}, r.title + " (" + r.id + ")"), h("span", {}, runChips(r))),
      h("ul", { class: "dates" }, r.dates.map(function (d) { return h("li", {}, d); })),
      h("p", {}, r.taken + " of " + r.cap + " places held, " + r.booked + " booked" + (r.waiting ? ", " + r.waiting + " on the waitlist" : "") + ". " + r.terms.level + ". " + r.venue + "."),
      r.clashes.length ? h("p", { class: "warnline" }, "Overlaps with " + r.clashes.join(", ")) : null,
      h("div", { class: "btnrow" }, h("button", { type: "button", class: "btn small primary", "aria-label": "Open class " + r.id, onclick: function () { openRun(r.id); } }, "Open")));
  }

  function openRun(id) { current = id; draft = null; draw(); flash(""); window.scrollTo(0, 0); }

  function drawClasses() {
    var r = S.classes.find(function (x) { return x.id === current; });
    if (r) { drawRun(r); return; }
    var next = S.classes.filter(function (x) { return !x.finished && !x.cancelled; });
    var past = S.classes.filter(function (x) { return x.finished || x.cancelled; }).reverse();
    var todo = S.todo.length ? h("section", { class: "card attn" }, h("h2", {}, "Needs doing (" + S.todo.length + ")"),
      h("ul", { class: "todo" }, S.todo.map(function (t) {
        return h("li", {}, h("span", {}, t.text), button("Open", function () { if (t.classId) { openRun(t.classId); jump(t.bookingId); } else { go("page"); } }));
      }))) : null;
    show("panel-classes", todo,
      S.classes.length ? card(h("h2", {}, "Coming up"),
        next.length ? next.map(runCard) : h("p", { class: "hint" }, "No class is coming up. Publish one below.")) : null,
      publishForm(), S.classes.length ? pasteBox() : null,
      past.length ? card(fold("past", "Over or cancelled (" + past.length + ")", past.map(runCard))) : null);
  }

  function jump(id) {
    var el = id && $("b-" + id);
    if (el) { el.scrollIntoView({ block: "start" }); el.focus(); }
  }

  // ---------- one class ----------

  function result(label, minor) {
    return h("div", { class: minor < 0 ? "minus" : "" }, h("b", {}, minor < 0 ? "Loses " + money(-minor) : "Makes " + money(minor)), h("span", {}, label));
  }

  function drawRun(r) {
    var t = r.terms, live = !r.cancelled && !r.finished;
    var warn = [];
    r.clashes.forEach(function (c) { warn.push("Overlaps with " + c + "."); });
    if (live && !r.breakEven) { warn.push("Each guest costs more than they pay, so this class loses money however many come."); }
    if (live && r.breakEven > r.cap) { warn.push("It takes " + r.breakEven + " guests to cover the costs and the class holds " + r.cap + ". It loses money even when full."); }
    if (live && (r.kitNowMinor !== t.kitMinor || r.fixedNowMinor !== t.fixedMinor || r.priceNowMinor !== t.priceMinor)) {
      warn.push("The workshop has changed since this class was published. Now: materials " + money(r.kitNowMinor) + " per person, class costs " + money(r.fixedNowMinor) + ", price " + money(r.priceNowMinor) +
        ". This class still uses materials " + money(t.kitMinor) + ", class costs " + money(t.fixedMinor) + ", price " + money(t.priceMinor) + ".");
    }

    show("panel-classes",
      h("p", {}, button("Back to all classes", function () { current = ""; draft = null; draw(); flash(""); })),
      card(h("div", { class: "item-head" }, h("h2", {}, r.title + " (" + r.id + ")"), h("p", {}, runChips(r))),
        h("ul", { class: "dates" }, r.dates.map(function (d) { return h("li", {}, d); })),
        h("p", {}, r.venue + ". " + t.level + ". " + money(t.priceMinor) + " per person, deposit " + (t.depositMinor ? money(t.depositMinor) : "not asked") + "."),
        h("div", { class: "figures" },
          h("div", {}, h("b", {}, r.taken + " of " + r.cap), h("span", {}, "places held")),
          h("div", {}, h("b", {}, String(r.booked)), h("span", {}, t.depositMinor ? "places with the deposit in" : "places booked, no deposit asked")),
          h("div", {}, h("b", {}, String(r.waiting)), h("span", {}, "people on the waitlist")),
          h("div", {}, h("b", {}, money(r.receivedMinor)), h("span", {}, "money you hold for this class")),
          r.cancelled ? null : [h("div", {}, h("b", {}, money(r.toCollectMinor)), h("span", {}, "still to collect")),
            h("div", {}, h("b", {}, r.breakEven || "Never"), h("span", {}, "guests to cover the costs")),
            result("counting only the " + r.booked + " booked", r.resultBookedMinor),
            result("if all " + r.taken + " holding a place pay and come", r.resultHeldMinor)]),
        warn.length ? h("ul", { class: "warnings" }, warn.map(function (w) { return h("li", {}, w); })) : null,
        h("div", { class: "btnrow" }, button("Print the roster", function () { printRoster(r); })),
        live ? fold("change" + r.id, "Change dates, place or size", changeForm(r)) : null,
        live ? fold("cancel" + r.id, "Cancel this class",
          h("p", { class: "hint" }, "Each guest stays on the list below until you move them or refund them."),
          button("Cancel this class", function () { change("class/cancel", { id: r.id }, "Class cancelled. Write to each guest below."); }, "danger")) : null,
        fold("log" + r.id, "History", history(r.log))),
      live ? card(fold("add" + r.id, "Add a booking", bookingForm(r))) : null,
      card(h("h2", {}, "Guests"), r.bookings.length ? r.bookings.map(function (k) { return bookingCard(r, k); }) : h("p", { class: "hint" }, "Nobody yet.")));
  }

  function history(log) { return h("ul", { class: "history" }, (log || []).map(function (e) { return h("li", {}, e.at + ": " + e.what); })); }

  function changeForm(r) {
    var rows = sessionRows(r.sessions);
    return form(function (f) {
      change("class/change", { id: r.id, sessions: rows.read(), venue: f.venue.value, cap: whole(f.cap.value), listed: f.listed.checked },
        function () { return S.classes.some(function (x) { return x.id === r.id && x.bookings.some(function (k) { return k.needsReply; }); }) ? "Saved. Some guests have not agreed to the change yet: write to them below." : "Saved."; });
    }, "Save the change",
      h("p", { class: "hint" }, "If you change a date or the place, every guest is marked as not having agreed until you hear from them."),
      rows.el, h("div", { class: "grid" }, field("Where", input("venue", r.venue)), field("Places", input("cap", r.cap, { type: "number", min: 1 }))),
      tick("listed", r.listed, "Show it on my booking page"));
  }

  function bookingForm(r) {
    var d = draft && draft.classId === r.id ? draft : { name: "", phone: "", places: 1, note: "" };
    var add = function (f, waitlist) {
      change("booking/add", { classId: r.id, name: f.name.value, phone: f.phone.value, places: whole(f.places.value), waitlist: waitlist },
        function () {
          var k = S.classes.find(function (x) { return x.id === r.id; }).bookings.reduce(function (a, b) { return +b.id.slice(2) > +a.id.slice(2) ? b : a; });
          draft = null; unfolded["msg" + k.id] = true; draw(); jump(k.id);
          return k.name + " is " + (k.state === "waitlist" ? "on the waitlist." : k.status === "booked" ? "booked." : "holding " + count(k.places, "place") + ". Now ask for the deposit.");
        });
    };
    var f = form(function (e) { add(e, false); }, "Hold the places",
      d.warning ? h("p", { class: "warnline" }, d.warning) : null,
      d.note ? h("p", { class: "note" }, "The guest wrote: " + d.note) : null,
      h("div", { class: "grid" }, field("Name", input("name", d.name, { maxlength: 120 })),
        field("Phone", input("phone", d.phone, { type: "tel", maxlength: 24 }), "+ and country code if from abroad"),
        field("Places", input("places", d.places, { type: "number", min: 1 }), "people in this party")));
    f.querySelector(".btnrow").append(h("button", { type: "button", class: "btn ghost", onclick: function () { add(f.elements, true); } }, "Put on the waitlist"));
    return f;
  }

  // ---------- one guest ----------

  var kinds = { "booked": "good", "came": "good", "awaiting deposit": "wait", "part of deposit paid": "wait", "waitlist": "", "did not come": "bad", "cancelled": "" };

  function bookingCard(r, k) {
    var holds = k.state === "active", open = holds || k.state === "waitlist";
    var act = function (name, op, done) { return function () { change("booking/" + name, Object.assign({ id: k.id }, op), done); }; };
    var status = k.status === "booked" && !k.depositMinor ? "booked, no deposit asked" : k.status;
    var lines = [];
    if (holds && !r.cancelled) {
      lines.push(h("p", {}, "Price " + money(k.totalMinor) + ". Received " + money(k.paidMinor) + ". " + (k.balanceMinor < 0 ? "Paid " + money(-k.balanceMinor) + " too much." : "Balance " + money(k.balanceMinor) + ".")));
      if (k.depositShortMinor) { lines.push(h("p", { class: k.overdue ? "warnline" : "" }, "Deposit still to come: " + money(k.depositShortMinor) + ", due " + k.holdUntil + (k.overdue ? ". Overdue." : "."))); }
    } else if (k.paidMinor) {
      lines.push(h("p", {}, "You hold " + money(k.paidMinor) + (k.kept ? ", which you decided to keep." : ".")));
    }
    if (k.toSettleMinor) { lines.push(h("p", { class: "warnline" }, "Refund " + money(k.toSettleMinor) + (holds ? ", or move them to another class." : ", or record that you are keeping it."))); }
    if (k.needsReply && !r.cancelled) { lines.push(h("p", { class: "warnline" }, "Has not agreed to the changed date or place.")); }

    var quick = [];
    if (k.canOffer) { quick.push(button("Give them the place", act("offer", {}, function () { unfolded["msg" + k.id] = true; draw(); jump(k.id); return "Places held for " + k.name + ". Tell them now."; }), "primary")); }
    if (k.needsReply && !r.cancelled) { quick.push(button("They agreed", act("agree", {}))); }
    if (holds && r.started && !r.cancelled) {
      if (k.attendance !== "came") { quick.push(button("Came", act("attend", { value: "came" }))); }
      if (k.attendance !== "no-show") { quick.push(button("Did not come", act("attend", { value: "no-show" }))); }
      if (k.attendance) { quick.push(button("Remove the mark", act("attend", { value: "" }))); }
    }
    if (k.state === "cancelled" && !r.cancelled && !r.finished) { quick.push(button("Undo the cancellation", act("restore", {}))); }
    if (k.state === "cancelled" && k.toSettleMinor) { quick.push(button("Keep the money", function () { change("payment/keep", { id: k.id }, "Recorded that you are keeping it."); })); }

    return h("div", { class: "item" + (open ? "" : " gone"), id: "b-" + k.id, tabindex: "-1" },
      h("div", { class: "top" }, h("h3", {}, k.name + " (" + k.id + ")"), chip(status, k.overdue ? "bad" : kinds[k.status])),
      h("p", {}, count(k.places, "place") + (k.phone ? ", +" + k.phone : ", no phone number")), lines,
      quick.length ? h("div", { class: "btnrow" }, quick) : null,
      h("div", { class: "folds" },
        k.messages.length ? fold("msg" + k.id, "Messages to send", k.messages.map(function (m) { return message(k, m); })) : null,
        fold("pay" + k.id, "Money", payments(r, k)),
        open && !k.attendance ? fold("edit" + k.id, "Change name, phone or number of people", form(function (f) {
          change("booking/edit", { id: k.id, name: f.name.value, phone: f.phone.value, places: whole(f.places.value) });
        }, "Save", h("div", { class: "grid" }, field("Name", input("name", k.name)), field("Phone", input("phone", k.phone ? "+" + k.phone : "", { type: "tel" })), field("Places", input("places", k.places, { type: "number", min: 1 }))))) : null,
        open && k.attendance !== "came" ? fold("move" + k.id, "Move to another class", moveForm(r, k)) : null,
        holds && k.depositShortMinor ? fold("ext" + k.id, "Give more time for the deposit", form(function (f) {
          change("booking/extend", { id: k.id, until: f.until.value }, "Deadline moved.");
        }, "Save the deadline", field("New deadline", h("input", { type: "date", name: "until", value: k.holdUntil })))) : null,
        open && !k.attendance ? fold("end" + k.id, "Cancel this booking", form(function (f) {
          change("booking/cancel", { id: k.id, reason: f.reason.value }, function () { return k.paidMinor > 0 ? "Cancelled. You still hold " + money(k.paidMinor) + ": refund it or record that you are keeping it." : "Cancelled. The places are free again."; });
        }, "Cancel the booking", field("Why", select("reason", "", [["", "Choose a reason"], ["guest", "The guest cancelled"], ["no-deposit", "The deposit did not come"], ["new-date", "The new date does not suit them"], ["studio", "I cancelled"]])))) : null,
        fold("log" + k.id, "History", history(k.log))));
  }

  function message(k, m) {
    var said = h("span", { class: "hint", role: "status" });
    return h("div", {}, h("h4", {}, m.label), h("div", { class: "msg" }, m.text),
      m.qr ? h("div", {}, h("img", { class: "qr", src: "api/qr/" + k.id + "?at=" + k.paidMinor + "-" + k.totalMinor, alt: "UPI code for the amount in this message" }),
        h("p", { class: "hint" }, "Best scanned from your screen. Some UPI apps limit or refuse a code opened from a saved picture. Then the guest types your UPI ID instead.")) : null,
      h("div", { class: "btnrow" },
        m.whatsapp ? h("a", { class: "btn small primary", href: m.whatsapp, target: "_blank", rel: "noopener noreferrer" }, "Open in WhatsApp") : null,
        m.sms ? h("a", { class: "btn small ghost", href: m.sms }, "Open as a text") : null,
        button("Copy", function () { navigator.clipboard.writeText(m.text).then(function () { said.textContent = "Copied."; }, function () { said.textContent = "Could not copy. Select the text yourself."; }); }),
        button("I have sent it", function () { change("booking/sent", { id: k.id, label: m.label }, "Noted in the history."); })), said);
  }

  function moveForm(r, k) {
    var to = S.classes.filter(function (x) { return x.id !== r.id && !x.cancelled && !x.finished; });
    if (!to.length) { return h("p", { class: "hint" }, "There is no other class to move to. Publish one first."); }
    var pick = select("to", "", [["", "Choose a class"]].concat(to.map(function (x) { return [x.id, x.id + " " + x.title + ", " + x.dates[0] + ", " + count(x.free, "place") + " left"]; })));
    var note = h("p", { class: "hint", role: "status" }), keep = tick("keep", false, "Keep the price and deposit they first agreed to");
    var tell = function () {
      var x = to.find(function (y) { return y.id === pick.value; });
      if (!x) { note.textContent = ""; return; }
      var price = keep.firstChild.checked ? k.priceMinor : x.terms.priceMinor;
      note.textContent = count(k.places, "place") + " at " + money(price) + " is " + money(price * k.places) + ". They have paid " + money(k.paidMinor) + ", which moves with them.";
    };
    pick.addEventListener("change", tell); keep.firstChild.addEventListener("change", tell);
    return form(function (f) {
      change("booking/move", { id: k.id, classId: f.to.value, keepPrice: f.keep.checked }, function () { current = f.to.value; unfolded["msg" + k.id] = true; draw(); jump(k.id); return k.name + " moved to this class. Send them the new details."; });
    }, "Move them", field("To", pick), keep, note);
  }

  function payments(r, k) {
    var undone = {};
    k.payments.forEach(function (p) { if (p.reverses) { undone[p.reverses] = p.id; } });
    var names = { received: "Received", refund: "Refunded", reversal: "Correction" };
    // On a phone each row stacks with its labels (data-label), so no amount is cut mid-digit.
    var table = k.payments.length ? h("div", { class: "tablewrap", tabindex: "0", role: "region", "aria-label": "Payments for " + k.id }, h("table", { class: "breakdown pays" },
      h("thead", {}, h("tr", {}, ["Entry", "Date paid", "What", "How"].map(function (x) { return h("th", {}, x); }), h("th", { class: "num" }, "Amount"), h("th", {}, "Recorded"), h("th", {}, "Correct it"))),
      h("tbody", {}, k.payments.map(function (p) {
        return h("tr", {}, h("td", { "data-label": "Entry" }, p.id), h("td", { "data-label": "Date paid" }, p.date), h("td", { "data-label": "What" }, names[p.kind] + (p.reverses ? " of " + p.reverses : "") + (undone[p.id] ? ", reversed by " + undone[p.id] : "")),
          h("td", { "data-label": "How" }, p.method + (p.ref ? " " + p.ref : "")), h("td", { class: "num", "data-label": "Amount" }, money(p.amountMinor)), h("td", { "data-label": "Recorded" }, p.recordedAt.slice(0, 16).replace("T", " ")),
          h("td", { "data-label": "Correct it" }, p.kind === "reversal" || undone[p.id] ? "" : button("Entered by mistake", function () {
            if (window.confirm("Reverse entry " + p.id + "? Use this only for a typing mistake. It does not send money back.")) { change("payment/reverse", { id: p.id }, "Entry reversed."); }
          })));
      })))) : null;
    var ph = S.settings.market === "PH";
    var entry = function (refund) {
      return form(function (f) {
        // A page left open overnight must not offer yesterday: an untouched date is read now.
        var date = f.date.value === f.date.dataset.shown ? todayHere() : f.date.value;
        change("payment/add", { bookingId: k.id, refund: refund, amount: f.amount.value, method: f.method.value, ref: f.ref.value, date: date, seen: f.seen.checked },
          function () { unfolded["msg" + k.id] = !refund; draw(); jump(k.id); return refund ? "Refund recorded." : "Payment recorded."; });
      }, refund ? "Record the refund" : "Record the payment",
        h("div", { class: "grid" },
          field("Amount", input("amount", refund ? "" : typed(k.depositShortMinor || Math.max(0, k.balanceMinor)), { inputmode: "decimal" })),
          field("How", select("method", ph ? "gcash" : "upi", [ph ? ["gcash", "GCash"] : ["upi", "UPI"], ["cash", "Cash"], ["bank", "Bank transfer"], ["other", "Other"]])),
          field("Reference", input("ref", ""), "from your own app"),
          field("Date paid", h("input", { type: "date", name: "date", value: todayHere(), "data-shown": todayHere() }))),
        tick("seen", false, refund ? "I have sent this money back" : "I have seen this money in my own account or cash box"));
    };
    return [table, h("h4", {}, "Money received"), entry(false), k.paidMinor > 0 ? fold("ref" + k.id, "Record a refund you have paid", entry(true)) : null];
  }

  function printRoster(r) {
    var rows = function (list) {
      return h("table", {}, h("thead", {}, h("tr", {}, ["Name", "People", "Phone", "Status", "To collect"].concat(r.sessions.map(function (s) { return "Came " + s.date.slice(8) + "/" + s.date.slice(5, 7); })).map(function (x) { return h("th", {}, x); }))),
        h("tbody", {}, list.map(function (k) {
          return h("tr", {}, [k.name + " (" + k.id + ")", String(k.places), k.phone ? "+" + k.phone : "", k.status + (k.needsReply ? ", has not agreed to the new date" : ""), k.state === "active" ? money(Math.max(0, k.balanceMinor)) : ""].map(function (x) { return h("td", {}, x); }),
            r.sessions.map(function () { return h("td", {}); }));
        })));
    };
    var active = r.bookings.filter(function (k) { return k.state === "active"; }), wait = r.bookings.filter(function (k) { return k.state === "waitlist"; });
    show("sheet", h("h1", {}, r.title + " (" + r.id + ")" + (r.cancelled ? ", CANCELLED" : "")), r.dates.map(function (d) { return h("div", {}, d); }), h("div", {}, r.venue),
      h("p", {}, r.taken + " of " + r.cap + " places held. Printed " + S.today + "; bookings may have changed since."),
      active.length ? rows(active) : h("p", {}, "Nobody holds a place."), wait.length ? [h("h2", {}, "Waitlist, in order"), rows(wait)] : null);
    document.body.classList.add("roster");
    window.print();
    document.body.classList.remove("roster");
  }

  // ---------- workshops ----------

  function drawWorkshops() {
    if (editing && onForm === editing) { return; }
    onForm = editing;
    if (editing) { workshopForm(editing === "new" ? null : S.workshops.find(function (w) { return w.id === editing; })); return; }
    var item = function (w) {
      var p = w.pricing;
      return h("div", { class: "item" + (w.archived ? " gone" : "") },
        h("div", { class: "top" }, h("h3", {}, w.title), h("span", {}, chip(w.level), w.archived ? chip("put away") : null)),
        h("p", {}, money(p.priceMinor) + " per person. Materials " + money(p.kitMinor) + ", class costs " + money(p.fixedMinor) + ". " + (p.breakEven ? "Covers its costs from " + count(p.breakEven, "guest") + "." : "Never covers its costs.")),
        p.warnings.length ? h("ul", { class: "warnings" }, p.warnings.map(function (x) { return h("li", {}, x); })) : null,
        h("div", { class: "btnrow" }, h("button", { type: "button", class: "btn small ghost", "aria-label": "Edit " + w.title, onclick: function () { editing = w.id; draw(); flash(""); } }, "Edit"),
          button(w.archived ? "Bring back" : "Put away", function () { change("archive", { id: w.id, archived: !w.archived }); })));
    };
    show("panel-workshops", card(h("h2", {}, "Your workshops"),
      S.workshops.length ? S.workshops.map(item) : h("p", { class: "hint" }, "A workshop is something you teach, with its materials and price. You publish dated classes of it under Classes."),
      h("div", { class: "btnrow" }, h("button", { type: "button", class: "btn primary", onclick: function () { editing = "new"; draw(); flash(""); } }, "Add a workshop"))));
  }

  function workshopForm(w) {
    var kitBox = h("div", {}), fixedBox = h("div", {}), out = h("div", { "aria-live": "polite" }), timer = 0, asked = 0;
    var cur = S.settings.market === "PH" ? "₱" : "₹";
    function kitRow(k) {
      var cost = h("span", { class: "line" });
      var row = h("div", { class: "costrow" }, h("div", { class: "grid" },
        field("Material", input("k-name", k.name, { placeholder: "Clay" })),
        field("Pack cost, " + cur, input("k-cost", k.packCostMinor === 0 ? "0" : typed(k.packCostMinor), { inputmode: "decimal" })),
        field("Unit", input("k-unit", k.unit, { placeholder: "kg" }), "for both amounts"),
        field("Pack size", input("k-size", k.packSizeMilli ? milli(k.packSizeMilli) : "", { inputmode: "decimal" })),
        field("Used per person", input("k-use", k.perPersonMilli ? milli(k.perPersonMilli) : "", { inputmode: "decimal" }), "with waste")),
        h("div", { class: "end" }, cost, button("Remove", function () { row.remove(); ask(); })));
      kitBox.append(row);
    }
    function fixedRow(x) {
      var row = h("div", { class: "costrow" }, h("div", { class: "grid" },
        field("What it is", input("x-name", x.name, { placeholder: "Your teaching time" })),
        field("Cost for the whole class, " + cur, input("x-cost", x.costMinor === 0 ? "0" : typed(x.costMinor), { inputmode: "decimal" }))),
        h("div", { class: "end" }, h("span", {}), button("Remove", function () { row.remove(); ask(); })));
      fixedBox.append(row);
    }
    var v = w || { title: "", craft: "", level: "", about: "", includes: "", cap: "", planned: "", kit: [{}], fixed: [{}], profitMinor: 0, taxBps: 0, roundToMinor: 1000, ownPriceMinor: 0, depositMinor: 0 };
    v.kit.forEach(kitRow); v.fixed.forEach(fixedRow);

    function read(f) {
      var rows = function (box, names) {
        return Array.from(box.children).map(function (r) { return names.map(function (n) { return r.querySelector("[name=" + n + "]").value; }); })
          .filter(function (vals) { return vals.some(function (x) { return x.trim(); }); });
      };
      return {
        id: w ? w.id : "", title: f.title.value, craft: f.craft.value, level: f.level.value, about: f.about.value, includes: f.includes.value,
        cap: whole(f.cap.value), planned: whole(f.planned.value),
        kit: rows(kitBox, ["k-name", "k-unit", "k-cost", "k-size", "k-use"]).map(function (x) { return { name: x[0], unit: x[1], packCost: x[2], packSize: x[3], perPerson: x[4] }; }),
        fixed: rows(fixedBox, ["x-name", "x-cost"]).map(function (x) { return { name: x[0], cost: x[1] }; }),
        profit: f.profit.value, taxPct: f.taxPct.value, roundTo: whole(f.roundTo.value), ownPrice: f.ownPrice.value, deposit: f.deposit.value
      };
    }
    function ask() { clearTimeout(timer); timer = setTimeout(quote, 250); }
    function quote() {
      var mine = ++asked;
      send("api/quote", read(el.elements)).then(function (r) {
        if (mine !== asked) { return; } // a newer answer is on its way
        var p = r.data;
        if (!r.ok || p.incomplete) {
          out.replaceChildren(h("p", { class: "hint" }, "No price yet: " + (p.incomplete || p.error) + "."));
          return;
        }
        var full = Array.from(kitBox.children).filter(function (row) { return Array.from(row.querySelectorAll("input")).some(function (i) { return i.value.trim(); }); });
        full.forEach(function (row, i) { row.querySelector(".line").textContent = money(p.kitLinesMinor[i]) + " per person"; });
        var line = function (label, minor, cls) { return h("tr", { class: cls }, h("td", {}, label), h("td", { class: "num" }, money(minor))); };
        var own = el.elements.ownPrice.value.trim();
        out.replaceChildren(
          h("div", { class: "result-primary" }, h("div", { class: "k" }, own ? "Your own price, per person" : "Price per person"), h("div", { class: "v" }, money(p.priceMinor)),
            h("div", { class: "sub" }, p.breakEven ? "Covers its costs from " + count(p.breakEven, "guest") + "." : "Never covers its costs.")),
          h("table", { class: "breakdown" }, h("tbody", {}, line("Materials per person", p.kitMinor), line("Share of class costs (" + money(p.fixedMinor) + " ÷ " + el.elements.planned.value + ")", p.fixedShareMinor),
            line("Profit per person", p.profitMinor), line("Before tax", p.beforeTaxMinor, "sub"), line("Calculated price, with tax, rounded up", p.calculatedMinor, "total"), p.taxMinor ? line("Tax inside " + money(p.priceMinor), p.taxMinor, "sub") : null)),
          h("h3", {}, "What the class makes"),
          h("table", { class: "breakdown" }, h("tbody", {}, p.outcomes.map(function (o) { return h("tr", {}, h("td", {}, "With " + count(o.people, "guest")), h("td", { class: "num" + (o.resultMinor < 0 ? " neg" : "") }, o.resultMinor < 0 ? "loses " + money(-o.resultMinor) : "makes " + money(o.resultMinor))); }))),
          h("p", { class: "hint" }, "After every cost you listed above. If your own time is not listed, it is not paid for here."),
          p.warnings.length ? h("ul", { class: "warnings" }, p.warnings.map(function (x) { return h("li", {}, x); })) : "");
      }).catch(function (e) { out.replaceChildren(h("p", { class: "warnline" }, e.message)); });
    }

    var el = form(function (f) {
      change("workshop", read(f), function () { editing = null; draw(); return "Workshop saved."; });
    }, "Save the workshop",
      h("div", { class: "grid" }, field("Title", input("title", v.title, { placeholder: "Wheel pottery for beginners" })), field("Craft", input("craft", v.craft, { placeholder: "Pottery" })),
        field("Skill level", select("level", v.level, [["", "Choose a level"]].concat(S.levels.map(function (l) { return [l, l]; }))))),
      field("What guests will do", h("textarea", { name: "about", rows: 3, value: v.about })),
      field("What is included", h("textarea", { name: "includes", rows: 2, value: v.includes })),
      h("div", { class: "grid" }, field("Largest group", input("cap", v.cap, { type: "number", min: 1 }), "people you can teach at once"),
        field("Group you plan on", input("planned", v.planned, { type: "number", min: 1 }), "how many usually come, not a full class")),
      h("h3", {}, "Materials each person uses, all sessions together"), kitBox, button("Add a material", function () { kitRow({}); }),
      h("h3", {}, "Costs for the whole class, all sessions together"),
      h("p", { class: "hint" }, "Paid once however many come: your own teaching and clearing-up time, a helper, the room, firing."),
      fixedBox, button("Add a class cost", function () { fixedRow({}); }),
      h("h3", {}, "Price"),
      h("div", { class: "grid" }, field("Profit per person, " + cur, input("profit", typed(v.profitMinor), { inputmode: "decimal" })),
        field("GST or VAT, %", input("taxPct", typed(v.taxBps), { inputmode: "decimal" }), "leave empty if you are not registered. Check the current rate"),
        field("Round the price up to", select("roundTo", String(v.roundToMinor / 100), ["1", "5", "10", "50", "100"].map(function (n) { return [n, cur + n]; }))),
        field("Your own price, " + cur, input("ownPrice", typed(v.ownPriceMinor), { inputmode: "decimal" }), "empty to use the calculated one, else tax included"),
        field("Deposit per person, " + cur, input("deposit", typed(v.depositMinor), { inputmode: "decimal" }))),
      out);
    el.addEventListener("input", ask);
    el.querySelector(".btnrow:last-child").append(h("button", { type: "button", class: "btn ghost", onclick: function () { editing = null; draw(); flash("Nothing was changed."); } }, "Close without saving"));
    show("panel-workshops", card(h("h2", {}, w ? "Change " + w.title : "New workshop"),
      w ? h("p", { class: "hint" }, "New figures and a new skill level apply to classes you publish from now on. New words change everywhere.") : null, el));
    quote();
  }

  // ---------- booking page ----------

  function savePage() {
    fetch("api/page").then(function (r) {
      return r.text().then(function (t) { if (!r.ok) { throw new Error(JSON.parse(t).error); } return t; });
    }).then(function (html) {
      var url = URL.createObjectURL(new Blob([html], { type: "text/html" }));
      var a = h("a", { href: url, download: "booking-page.html" });
      document.body.append(a); a.click(); a.remove();
      setTimeout(function () { URL.revokeObjectURL(url); }, 10000);
      return change("page/saved", {}, "Saved as booking-page.html in your downloads. Now replace the copy your guests see.");
    }).catch(function (e) { flash(e.message, true); });
  }

  function drawPage() {
    var p = S.page, off = !!p.blocker;
    show("panel-page", card(h("h2", {}, "Your booking page"),
      h("p", {}, "One web page with your coming classes, prices, skill levels and places left. A guest fills in a short form, and their phone opens a WhatsApp or text message to you with the request. You paste it under Classes."),
      p.blocker ? h("p", { class: "warnline" }, p.blocker) : null,
      h("p", {}, count(p.listed, "class", "classes") + " on the page. " + (p.savedAt ? "You last saved it on " + p.savedAt + "." : "You have not saved it yet.")),
      p.stale ? h("p", { class: "warnline" }, "Something on it has changed since then. Save it again and replace the old copy, or guests will see old dates or places.") : null,
      h("div", { class: "btnrow" }, h("button", { type: "button", class: "btn primary", disabled: off, onclick: savePage }, "Save the page"),
        off ? null : h("a", { class: "btn ghost", href: "api/page", target: "_blank" }, "Look at it first")),
      h("h3", {}, "Putting it online"),
      h("p", { class: "hint" }, "This tool does not put anything online. The page is a single file: upload it to any web host, or to the website you already have, and share its link."),
      h("p", { class: "hint" }, "The page cannot update itself. It says when the places were counted, hides classes that have begun, and tells guests that a request is not a booking. Save and upload it again after bookings, changes and cancellations."),
      h("p", { class: "hint" }, "It never shows guests' names or numbers, your costs, or your payment details. Guests are told to wait for your reply before paying.")));
  }

  // ---------- settings ----------

  function drawSettings() {
    var s = S.settings;
    var market = select("market", s.market, [["IN", "India (rupees, UPI)"], ["PH", "Philippines (pesos, GCash)"]]);
    if (S.workshops.length) { market.disabled = true; }
    var pay = h("div", {});
    var upi = field("UPI ID", input("upi", s.upi, { placeholder: "name@bank" }), "guests pay the deposit to this");
    var gcash = field("GCash number", input("gcash", s.gcash ? "+" + s.gcash : "", { type: "tel", placeholder: "09" }), "guests send the deposit to this");
    var swap = function () { upi.hidden = market.value !== "IN"; gcash.hidden = !upi.hidden; };
    market.addEventListener("change", swap); swap();
    pay.append(upi, gcash);
    show("panel-settings", card(h("h2", {}, "Settings"), form(function (f) {
      change("settings", { studio: f.studio.value, market: f.market.value, whatsapp: f.whatsapp.value, upi: f.upi.value, gcash: f.gcash.value, policy: f.policy.value, holdDays: whole(f.holdDays.value) });
    }, "Save settings",
      h("div", { class: "grid" }, field("Studio name", input("studio", s.studio), "guests see this"), field("Country", market, S.workshops.length ? "fixed once you have workshops" : "")),
      h("div", { class: "grid" }, field("Your WhatsApp number", input("whatsapp", s.whatsapp ? "+" + s.whatsapp : "", { type: "tel" }), "booking requests go here"), pay,
        field("Days to pay the deposit", input("holdDays", s.holdDays, { type: "number", min: 1, max: 30 }))),
      field("Your deposit and cancellation terms", h("textarea", { name: "policy", rows: 4, value: s.policy }), "shown on the booking page and in messages"),
      h("p", { class: "hint" }, "Say in plain words when a deposit is refunded, and what happens if you cancel. The law may give guests rights your terms cannot remove. Check the current rules."))));
  }

  // ---------- start ----------

  function draw() {
    drawClasses(); drawWorkshops(); drawPage(); drawSettings();
    $("data-file").textContent = S.dataFile;
  }

  function go(tab) {
    document.querySelectorAll("[data-tab]").forEach(function (b) {
      b.setAttribute("aria-pressed", String(b.dataset.tab === tab));
      $("panel-" + b.dataset.tab).hidden = b.dataset.tab !== tab;
    });
  }
  document.querySelectorAll("[data-tab]").forEach(function (b) {
    b.addEventListener("click", function () { go(b.dataset.tab); flash(""); });
  });

  function refresh() {
    return send("api/state").then(function (r) {
      if (!r.ok) { throw new Error(r.data.error); }
      S = r.data; draw();
    }).catch(function (e) { flash(e.message, true); });
  }
  refresh();
})();
