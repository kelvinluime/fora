# Focora Demo - A Trello-powered Pomodoro Timer
# This VHS tape demonstrates the actual Focora application

Output focora.gif

Set Shell "bash"  
Set FontSize 16
Set Width 1200
Set Height 700
Set Theme "Dracula"
Set Padding 20
Set TypingSpeed 50ms
Set PlaybackSpeed 2.0

# Start the application
Type "./focora" Enter

# Wait for app to load and show the main menu
Sleep 4s

# Navigate to "Select Board & Task" (should be first option, already selected)
# Press Enter to go to board selection
Enter
Sleep 3s

# We should now see the board selection screen
# Navigate through boards to show options, then select one
Down
Sleep 1s
Down
Sleep 1s
Up
Sleep 1s
# Select the current board
Enter  
Sleep 3s

# We should now see the task selection screen
# Navigate through tasks to show the user what's available
Down
Sleep 1s
Down
Sleep 1s
Down
Sleep 1s
Up
Sleep 1s
Up
Sleep 1s
# Select the current task
Enter
Sleep 3s

# Now we should be in the timer - let it run for a few seconds
Sleep 5s

# Pause the timer to show controls
Type "p"
Sleep 2s

# Resume the timer
Type "p"  
Sleep 3s

# Skip to break mode to show the break interface
Type "s"
Sleep 3s

# Skip break to show next session
Type "s"
Sleep 3s

# Go back to task selection
Type "b"
Sleep 2s

# Go back to main menu
Type "b" 
Sleep 2s

# Navigate to settings (typically second option)
Down Enter
Sleep 3s

# Go back to main menu
Escape
Sleep 1s

# Navigate to session history (typically third option)
Down Down Enter
Sleep 4s

# Go back to main menu
Escape
Sleep 1s

# Quit the application
Type "q"
Sleep 2s