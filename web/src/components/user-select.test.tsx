// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { UserSelect, userInitials } from "./user-select";

afterEach(cleanup);

describe("UserSelect", () => {
  it("derives clean initials from display name or username", () => {
    expect(userInitials("haoxindev", "Haoxin Lin")).toBe("HL");
    expect(userInitials("alice", "")).toBe("AL");
    expect(userInitials("alice", "Alice")).toBe("AL");
  });

  it("renders selected user display name and @name in trigger", () => {
    render(
      <UserSelect
        users={[
          { id: "usr_1", name: "haoxindev", display_name: "haoxin" },
          { id: "usr_2", name: "alice", display_name: "Alice Chen" }
        ]}
        value="haoxindev"
        onChange={vi.fn()}
      />
    );

    expect(screen.getByText("haoxin")).toBeTruthy();
    expect(screen.getByText("@haoxindev")).toBeTruthy();
  });
});
