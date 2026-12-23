import assert from "node:assert/strict";

export async function checkPinnedActions(dialog) {
  const positions = await dialog.evaluate(async el => {
    await Promise.all(el.getAnimations().map(a=>a.finished));
    const body = el.querySelector(".panel-body");
    const close = el.querySelector(".icon-button");
    const footer = el.querySelector(".panel-foot");
    const visible = (node) => {
      const {left,top,width,height} = node.getBoundingClientRect();
      return node.contains(document.elementFromPoint(left+width/2,top+height/2));
    };
    const measure = () => ({
      close:close.getBoundingClientRect().top,
      footer:footer.getBoundingClientRect().bottom,
      shown:visible(close) && visible(footer),
    });
    const initial = body.scrollTop;
    body.scrollTop=0;
    const start=measure();
    body.scrollTop=body.scrollHeight;
    const end=measure();
    const moved=body.scrollTop;
    body.scrollTop=initial;
    return {start,end,moved};
  });
  assert.ok(positions.moved>0,"Panel content must scroll independently");
  assert.ok(positions.start.shown,"Close and save controls must be reachable");
  assert.deepEqual(positions.start,positions.end,"Panel chrome must remain fixed while scrolling");
}
