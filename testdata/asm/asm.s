#include "textflag.h"

TEXT ·implemented(SB), NOSPLIT, $0-8
	CALL ·calledFromAsm(SB)
	MOVQ ·tableFromAsm(SB), AX
	RET

TEXT ·neverCalled(SB), NOSPLIT, $0-8
	RET
