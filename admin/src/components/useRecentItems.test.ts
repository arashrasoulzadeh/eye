import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useRecentItems } from "./useRecentItems";

describe("useRecentItems", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("highlights only arrivals after the first snapshot for three seconds", () => {
    const { result } = renderHook(() => useRecentItems());
    act(() => result.current.observe("scope", ["a"]));
    expect([...result.current.recent]).toEqual([]);
    act(() => result.current.observe("scope", ["b", "a"]));
    expect([...result.current.recent]).toEqual(["b"]);
    act(() => vi.advanceTimersByTime(2999));
    act(() => result.current.observe("scope", ["b", "a"]));
    expect(result.current.recent.has("b")).toBe(true);
    act(() => vi.advanceTimersByTime(1));
    expect(result.current.recent.size).toBe(0);
  });

  it("expires arrivals independently and does not highlight a new scope's history", () => {
    const { result, unmount } = renderHook(() => useRecentItems());
    act(() => result.current.observe("one", []));
    act(() => result.current.observe("one", ["a"]));
    act(() => vi.advanceTimersByTime(1000));
    act(() => result.current.observe("one", ["b", "a"]));
    act(() => vi.advanceTimersByTime(2000));
    expect([...result.current.recent]).toEqual(["b"]);
    act(() => result.current.observe("two", ["c"]));
    expect(result.current.recent.size).toBe(0);
    unmount();
    expect(vi.getTimerCount()).toBe(0);
  });
});
