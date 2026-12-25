// VALTIS Custom Cloudflare Worker Ping & Availability Endpoint (v1.2.0)
// Deploy free at https://workers.cloudflare.com (100,000 requests/day free tier).
//
// Supported routes:
//   GET /204    -> HTTP 204 No Content (fastest honest URLTest, zero response body)
//   GET /trace  -> Plain-text key=value trace (colo, country, ip, ts) compatible with VALTIS
//   GET /health -> Minimal JSON status
//
// Security notes:
// - Strictly sets Cache-Control: no-store so no CDN or ISP transparent proxy can cache the probe.
// - Never redirects (VALTIS rejects 3xx redirects to defeat ISP captive-portal spoofing).

export default {
  async fetch(request) {
    const url = new URL(request.url);
    const cf = request.cf || {};
    const colo = typeof cf.colo === "string" && cf.colo ? cf.colo : "UNKNOWN";
    const country = typeof cf.country === "string" && cf.country ? cf.country : "XX";
    const baseHeaders = {
      "Cache-Control": "no-store, no-cache, must-revalidate, max-age=0",
      "Pragma": "no-cache",
      "X-Valtis-Colo": colo,
    };

    if (request.method !== "GET" && request.method !== "HEAD") {
      return new Response("Method Not Allowed", { status: 405, headers: baseHeaders });
    }

    if (url.pathname === "/trace") {
      const ip = request.headers.get("CF-Connecting-IP") || "";
      const body = [
        `colo=${colo}`,
        `loc=${country}`,
        `ip=${ip}`,
        `ts=${Math.floor(Date.now() / 1000)}`,
        "http=http/2",
        "tls=TLSv1.3",
      ].join("\n") + "\n";
      return new Response(body, {
        status: 200,
        headers: {
          ...baseHeaders,
          "Content-Type": "text/plain; charset=utf-8",
        },
      });
    }

    if (url.pathname === "/health") {
      return new Response(JSON.stringify({ ok: true, colo, country }), {
        status: 200,
        headers: {
          ...baseHeaders,
          "Content-Type": "application/json; charset=utf-8",
        },
      });
    }

    // Default route ("/", "/204", "/generate_204"): zero-byte HTTP 204 No Content.
    return new Response(null, {
      status: 204,
      headers: baseHeaders,
    });
  },
};
