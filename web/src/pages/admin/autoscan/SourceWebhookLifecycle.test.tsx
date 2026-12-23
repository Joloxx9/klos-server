import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { setProfileToken } from "@/api/client";
import type { AutoscanSource } from "@/api/types";
import { WebhookEndpointSection } from "./WebhookEndpoint";
import { setupAutoscanAdmin } from "./autoscanTestSession.test-support";
vi.mock("@/hooks/queries/admin/libraries", () => ({ useAdminLibraries: () => ({ data: [] }) }));
const source: AutoscanSource = {
  id: "source-a",
  plugin_id: "plugin",
  capability_id: "cap",
  connection_id: null,
  enabled: true,
  delivery_mode: "webhook",
  poll_interval_seconds: null,
  path_rewrites: [],
  source_config: {},
  label: "Source",
  last_run_at: null,
  last_error: null,
  webhook_configured: true,
  webhook_url: "/api/v2/autoscan/webhooks/old-synthetic",
};
function mount(initial = source) {
  const client = new QueryClient({
    defaultOptions: { mutations: { retry: 3 }, queries: { retry: false } },
  });
  const view = (row: AutoscanSource) => (
    <QueryClientProvider client={client}>
      <WebhookEndpointSection source={row} />
    </QueryClientProvider>
  );
  const mounted = render(view(initial));
  return { client, rerender: (row: AutoscanSource) => mounted.rerender(view(row)) };
}
setupAutoscanAdmin();
/** A notice replaces the URL as wrapping text, and no input is left to clip it. */
function expectNotice(notice: string) {
  expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
  expect(screen.getByRole("status", { name: "Webhook delivery URL" })).toHaveTextContent(notice);
}
it("uncertain rotation hides old secret and disables copying and replacement", async () => {
  vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new Error("private-secret")));
  mount();
  fireEvent.click(screen.getByRole("button", { name: "Rotate webhook URL" }));
  fireEvent.click(screen.getByRole("button", { name: "Rotate" }));
  await waitFor(() => expectNotice("Reload this page before using or replacing this URL"));
  expect(screen.getByRole("button", { name: "Copy webhook URL" })).toBeDisabled();
  expect(screen.getByRole("button", { name: "Rotate webhook URL" })).toBeDisabled();
});
it("confirmation opened under an old PIN cannot send or reveal the old secret", async () => {
  const fetchMock = vi.fn();
  vi.stubGlobal("fetch", fetchMock);
  const view = mount();
  fireEvent.click(screen.getByRole("button", { name: "Rotate webhook URL" }));
  act(() => setProfileToken("pin-b"));
  view.rerender(source);
  fireEvent.click(screen.getByRole("button", { name: "Rotate" }));
  await waitFor(() => expectNotice("Select the original administrator profile to view this URL"));
  expect(fetchMock).not.toHaveBeenCalled();
});

it("copies the local-network URL only while the profile that opened the view is active", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(() => new Promise<Response>(() => {})),
  );
  const writeText = vi.fn(() => Promise.resolve());
  Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
  localStorage.setItem("autoscan_webhook_local_base", "http://192.168.1.10:8080");
  mount();

  fireEvent.click(screen.getByRole("button", { name: "Copy local webhook URL" }));
  await waitFor(() =>
    expect(writeText).toHaveBeenCalledWith(
      "http://192.168.1.10:8080/api/v2/autoscan/webhooks/old-synthetic",
    ),
  );

  writeText.mockClear();
  act(() => setProfileToken("pin-b"));
  // The view may already have hidden the button; either way nothing is copied.
  const copyLocal = screen.queryByRole("button", { name: "Copy local webhook URL" });
  if (copyLocal) fireEvent.click(copyLocal);
  await act(async () => {});
  expect(writeText).not.toHaveBeenCalled();
});
