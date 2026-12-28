(function () {
  "use strict";
  var two = function (n) { return (n < 10 ? "0" : "") + n; };
  var d = new Date();
  var now = d.getFullYear() + "-" + two(d.getMonth() + 1) + "-" + two(d.getDate()) + " " + two(d.getHours()) + ":" + two(d.getMinutes());
  var open = 0;
  document.querySelectorAll("article").forEach(function (a) {
    // This file does not update itself, so a class that has begun is hidden here.
    if (a.dataset.starts <= now) { a.hidden = true; } else { open++; }
  });
  document.getElementById("none").hidden = open > 0;

  var out = document.getElementById("out"), box = out.querySelector("textarea"), said = document.getElementById("copied");
  document.querySelectorAll("form").forEach(function (f) {
    f.addEventListener("submit", function (ev) {
      ev.preventDefault();
      var v = function (n) { return f.elements[n].value.replace(/\s+/g, " ").trim(); };
      var text = "Booking request\nClass: " + f.dataset.class + "\nStarts: " + f.dataset.first +
        "\nName: " + v("name") + "\nPhone: " + v("phone") + "\nPlaces: " + v("places") + (v("note") ? "\nNote: " + v("note") : "");
      box.value = text;
      said.textContent = "";
      var phone = document.body.dataset.phone, enc = encodeURIComponent(text);
      document.getElementById("wa").href = "https://wa.me/" + phone + "?text=" + enc;
      document.getElementById("sms").href = "sms:+" + phone + "?&body=" + enc;
      out.showModal();
    });
  });
  document.getElementById("copy").addEventListener("click", function () {
    box.focus(); box.select();
    var ok = function () { said.textContent = "Copied. Now paste it in a message to the studio."; };
    var no = function () { said.textContent = document.execCommand("copy") ? "Copied. Now paste it in a message to the studio." : "Could not copy. Select the text above and copy it yourself."; };
    if (navigator.clipboard) { navigator.clipboard.writeText(box.value).then(ok, no); } else { no(); }
  });
  document.getElementById("close").addEventListener("click", function () { out.close(); });
})();
