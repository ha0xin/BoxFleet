import { useCallback, useEffect, useRef, useState } from "react";

import { copyText, errorMessage } from "@/utils";

/**
 * Shared clipboard copy state with auto-clearing confirmation and a
 * screen-reader-safe live announcement (appending NBSP on repeats so VoiceOver
 * re-announces identical consecutive messages).
 */
export function useCopyFeedback(resetDelayMs = 2000) {
  const [copiedKey, setCopiedKey] = useState("");
  const [statusMessage, setStatusMessage] = useState("");
  const [error, setError] = useState("");
  const timerRef = useRef<number | null>(null);
  const lastAnnouncementRef = useRef("");

  const clearTimer = useCallback(() => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  }, []);

  useEffect(() => clearTimer, [clearTimer]);

  const announce = useCallback((message: string) => {
    const next = message === lastAnnouncementRef.current ? `${message}\u00A0` : message;
    lastAnnouncementRef.current = next;
    setStatusMessage(next);
  }, []);

  const reset = useCallback(() => {
    clearTimer();
    setCopiedKey("");
    setStatusMessage("");
    setError("");
  }, [clearTimer]);

  const copy = useCallback(
    async (value: string, key = "default", label?: string) => {
      try {
        await copyText(value);
        setError("");
        setCopiedKey(key);
        announce(label ? `Copied ${label}` : "Copied");
        clearTimer();
        timerRef.current = window.setTimeout(() => {
          setCopiedKey("");
          setStatusMessage("");
          timerRef.current = null;
        }, resetDelayMs);
      } catch (failure) {
        setError(errorMessage(failure, "Unable to copy to the clipboard."));
        announce("Copy failed");
      }
    },
    [announce, clearTimer, resetDelayMs]
  );

  return { copiedKey, statusMessage, error, copy, reset };
}
