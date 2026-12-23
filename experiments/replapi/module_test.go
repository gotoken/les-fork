package replapi

import "testing"

// E14: modules across inputs. The checker's loader and the evaluator's loader
// cache separately.
func TestE14Modules(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) { writeFile(t, dir, name+".les", body) }
	write("mod", "module mod\nprint \"load-mod;\"\nVal: Int = 1\nstruct T:\n    a: Int\n")
	write("renamed", "module other\nprint \"load-other;\"\nVal: Int = 7\n")

	t.Run("reimport_and_alias", func(t *testing.T) {
		p := NewPersistent(Options{BaseDir: dir})
		ok(t, p, "import mod\n", "load-mod;")
		ok(t, p, "import mod\n", "") // top-level effects run once per session
		ok(t, p, "import mod as m2\n", "")
		ok(t, p, "import \"mod\" as m3\n", "")
		ok(t, p, "v = mod::T(1)\ndef g(t: m2::T): t.a\n", "")
		ok(t, p, `print g(v), m3::Val, "\n"`+"\n", "11\n")
		// A module whose declared name differs from its path.
		ok(t, p, "import renamed\n", "load-other;")
		ok(t, p, "import renamed\n", "")
		ok(t, p, "import renamed as r2\nprint r2::Val\n", "7")
	})
	t.Run("retry_after_failure", func(t *testing.T) {
		p := NewPersistent(Options{BaseDir: dir})
		step(t, p, "import missing\n", StageType, "", "module file not found")
		write("missing", "module missing\nVal: Int = 5\n")
		ok(t, p, "import missing\nprint missing::Val\n", "5")

		write("tbad", "module tbad\nx: Int = \"s\"\n")
		step(t, p, "import tbad\n", StageType, "", "type error in module 'tbad'")
		write("tbad", "module tbad\nVal: Int = 3\n")
		ok(t, p, "import tbad\nprint tbad::Val\n", "3")

		write("bad", "module bad\nprint \"load-bad;\"\nx = (1 / 0)!\nVal: Int = 1\n")
		step(t, p, "import bad\n", StageRuntime, "load-bad;", "division by zero")
		// A failed module is run again, effects included.
		step(t, p, "import bad\n", StageRuntime, "load-bad;", "division by zero")
		write("bad", "module bad\nprint \"load-fixed;\"\nVal: String = \"two\"\n")
		ok(t, p, "import bad\nprint bad::Val\n", "load-fixed;two")
		// gap: the checker still has the first version of the module, whose
		// runtime failure it could not see.
		step(t, p, "s: String = bad::Val\n", StageType, "", "expected String, got Int")
	})
	t.Run("rewritten_file", func(t *testing.T) {
		write("re", "module re\nVal: Int = 1\n")
		p := NewPersistent(Options{BaseDir: dir})
		ok(t, p, "import re\n", "")
		write("re", "module re\nVal: String = \"two\"\nExtra: Int = 2\n")
		// No reload, under the same name or an alias.
		ok(t, p, "import re\nimport re as re2\nprint re::Val, re2::Val\n", "11")
		step(t, p, "print re::Extra\n", StageType, "", "undefined member 'Extra'")
	})
	t.Run("gap_static_and_runtime_versions_diverge", func(t *testing.T) {
		write("late", "module late\nVal: Int = 1\n")
		p := NewPersistent(Options{BaseDir: dir})
		step(t, p, "import late\nz: Int = \"s\"\n", StageType, "", "type mismatch")
		write("late", "module late\nVal: String = \"new\"\n")
		// Checked against the old file, evaluated from the new one.
		ok(t, p, "import late\nprint late::Val\n", "new")
		ok(t, p, "n: Int = late::Val\n", "")
		// An Int variable now holds a String.
		step(t, p, "print n + 1\n", StageRuntime, "", "unsupported binary operation new + 1")
	})
}
