import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  basePath: process.env.NEXT_PUBLIC_BASE_PATH || undefined,
  poweredByHeader: false,
  devIndicators: false,
  // The dashboard is its own project inside the Checky repository.
  turbopack: { root: __dirname },
  // Next.js must not write its own helper files into the project.
  agentRules: false,
};

export default nextConfig;
