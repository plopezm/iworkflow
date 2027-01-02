// The tests of an area aggregator (end2end/go/<area>.e2e.cjs), shared by all of them (CommonJS, no dependencies).
//   areaTests(area, parts, load): the tests of the parts, in the order the parts are listed.
// area: the name of the area (for the error messages). parts: the paths of the area files. load: the require of the aggregator,
// because the paths are relative to it; the parts load when the area runs.
// A part must export a non-empty `tests` array. A part that is a deliberate empty stub says so with `emptyStub: '<reason>'` and
// contributes no test. Any other part without tests is an error: a misspelled export must not make an area look empty.
function areaTests(area, parts, load) {
  return parts.flatMap((part) => {
    const spec = load(part);
    const tests = spec.tests;
    if (!Array.isArray(tests)) {
      throw new Error(`area ${area}: ${part} exports no tests array (export tests, or emptyStub: '<reason>' for a deliberate stub)`);
    }
    if (typeof spec.emptyStub === 'string' && spec.emptyStub.trim() !== '') {
      if (tests.length !== 0) throw new Error(`area ${area}: ${part} declares emptyStub but exports ${tests.length} test(s)`);
      return [];
    }
    if (tests.length === 0) {
      throw new Error(`area ${area}: ${part} exports an empty tests array (declare emptyStub: '<reason>' if it is a deliberate stub)`);
    }
    return tests;
  });
}

module.exports = { areaTests };
