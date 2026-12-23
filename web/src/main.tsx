import "@unownone/destiny/style.css";
import React from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter } from "react-router-dom";
import App from "./App";
import { Provider } from "react-redux";
import { setupListeners } from "@reduxjs/toolkit/query";
import { makeStore, workspaceApi } from "./store";
import { onAuthTransition } from "./api";
import { initPostHog } from "./analytics/posthog";
import "./styles.css";

const root = document.getElementById("root");
if (!root) {
  throw new Error("Missing #root");
}

const store = makeStore();
setupListeners(store.dispatch);
onAuthTransition(() => store.dispatch(workspaceApi.util.resetApiState()));
initPostHog();

createRoot(root).render(
  <React.StrictMode>
    <Provider store={store}>
      <BrowserRouter>
        <App />
      </BrowserRouter>
    </Provider>
  </React.StrictMode>,
);
