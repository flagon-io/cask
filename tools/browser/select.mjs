// Exercise the user-facing menu, including popovers inside modal dialogs.
export async function choose(trigger, choice) {
  await trigger.click();
  const menu = trigger.page().getByRole("listbox");
  const option = typeof choice === "object"
    ? menu.getByRole("option", { name: choice.label, exact: true })
    : menu.locator('[role="option"][data-value=' + JSON.stringify(String(choice)) + ']');
  await option.click();
  await menu.waitFor({ state: "detached" });
}
