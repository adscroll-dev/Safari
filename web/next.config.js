/** @type {import('next').NextConfig} */
const nextConfig = {
  reactStrictMode: true,
  async redirects() {
    return [
      // The Flutter web app lives in public/app/ as static files; Next.js
      // does not serve a directory index for public folders, so /app alone
      // would 404 — send it to the app's entry page.
      { source: '/app', destination: '/app/index.html', permanent: false },
    ];
  },
};
module.exports = nextConfig;
