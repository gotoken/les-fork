"""usage: apply.py REC_TREE  -- insert the recorder into a throw-away copy of the source tree"""
import sys,os,shutil
r=sys.argv[1]; h=os.path.dirname(os.path.abspath(__file__))
os.makedirs(r+'/pkg/zzrec',exist_ok=True); shutil.copy(h+'/rec.go',r+'/pkg/zzrec/rec.go')
def sub(f,*prs):
    p=os.path.join(r,f); s=open(p).read()
    for a,b in prs:
        assert s.count(a)==1,(f,a,s.count(a)); s=s.replace(a,b)
    open(p,'w').write(s)
sub('pkg/lexer/lexer.go',('// Clone returns an independent','// Source returns the whole input (recorder only).\nfunc (l *Lexer) Source() string { return string(l.source) }\n\n// Clone returns an independent'))
sub('pkg/ast/ast.go',('	ModuleName string\n	Body       []Stmt','	ModuleName string\n	RecID      uint64\n	Body       []Stmt'))
sub('pkg/parser/parser.go',
 ('	"les/pkg/lexer"\n','	"les/pkg/lexer"\n	"les/pkg/zzrec"\n'),
 ('	prog := &ast.Program{\n		Position: p.curPos(),','	prog := &ast.Program{\n		RecID: zzrec.ID(),\n		Position: p.curPos(),'),
 ('			p.nextToken()\n		}\n	}\n\n	return prog\n}','			p.nextToken()\n		}\n	}\n	zzrec.Event("parse", map[string]any{"prog": prog.RecID, "name": p.filename, "src": p.l.Source(), "errs": len(p.errors)})\n\n	return prog\n}'))
sub('pkg/types/infer.go',('	inf.checkedProgram = nil\n	inf.inferenceRuns++','	inf.checkedProgram = nil\n	if inf.recID == 0 {\n		inf.recID = zzrec.ID()\n	}\n	zzrec.Event("infer", map[string]any{"prog": prog.RecID, "inf": inf.recID, "legacy": inf.legacyEvaluation})\n	inf.inferenceRuns++'),
 ('type Inferencer struct {','type Inferencer struct {\n	recID uint64'),('	"les/pkg/typeid"\n','	"les/pkg/typeid"\n	"les/pkg/zzrec"\n'))
sub('pkg/types/loader.go',('	fml.cache[modPath] = modVal','	zzrec.Event("load", map[string]any{"path": modPath, "mod": modName, "canon": canonicalModulePath(targetFile), "prog": prog.RecID})\n	fml.cache[modPath] = modVal'),('	"les/pkg/typeid"\n','	"les/pkg/typeid"\n	"les/pkg/zzrec"\n'))
sub('pkg/eval/eval.go',('type Evaluator struct {','type Evaluator struct {\n	recID uint64'),
 ('(val Value, err error) {\n	if prog != nil && prog.Filename != "" {','(val Value, err error) {\n	if ev.recID == 0 {\n		ev.recID = zzrec.ID()\n	}\n	zzrec.Event("eval", map[string]any{"prog": prog.RecID, "evr": ev.recID, "checked": ev.checkedRun})\n	if prog != nil && prog.Filename != "" {'),
 ('	"les/pkg/types"\n','	"les/pkg/types"\n	"les/pkg/zzrec"\n'))
