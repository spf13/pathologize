package pathologize_test

import (
	"fmt"

	"github.com/spf13/pathologize"
)

func ExampleClean() {
	fmt.Println(pathologize.Clean("report:final.txt"))
	fmt.Println(pathologize.Clean("CON.txt"))
	fmt.Println(pathologize.Clean("  notes.  "))
	// Output:
	// reportfinal.txt
	// CON_.txt
	// notes
}

func ExampleCleanPath() {
	fmt.Println(pathologize.CleanPath(`C:/Users/dir:e*c?t<o>r|y/CON..`))
	// Output:
	// C:/Users/directory/CON_
}

func ExampleIsClean() {
	fmt.Println(pathologize.IsClean("notes.txt"))
	fmt.Println(pathologize.IsClean("CON.."))
	// Output:
	// true
	// false
}

func ExampleJoin() {
	fmt.Println(pathologize.Join("/srv/uploads", "../../etc/passwd"))
	// Output:
	// /srv/uploads/etc/passwd
}
