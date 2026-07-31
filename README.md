# ResRemote
Working with claude on remote server

# Problem
I have dev machine with very poor internet - so when i tried working with claude there it kept constantly disconnecting and interrupting session, so i had to send new prompt to restart - this was impossible to work.

So i installed claude on the VPS i'm renting and tried the remote claude web thing when you open a remote claude session in browser - but that used websocket to relay data between dev machine and VPS - poor internet - constant disconnects = impossible to work. 

Next i installed termius, and mosh protocol, and connected to a ssh terminal session on vps, started tmux and ran claude terminal there - this finally worked.

But after working a lot found this QoL issues:
- i have to tell claude to commit and push/pull all the time since i'm too lazy to type commands and have another mosh session
- when i type prompts in termius it can get unresponsive - like, i type something then have to wait til it finally appears - not convenient
- visually i prefer text in vscode claude extension to termius terminal
- scrolling is very inconvenient - page up/page down sends it to VPS that can be unresponsive - scrolling chat in vscode is much better; not to mention there're links to files i can click, better syntax highlight, etc
- scrolling is straight up impossible on an android termius client - swipes just moves the cursor in claude terminal, not scrolls the text above it

This gave me an idea of making some sort of software system which would enable me to work with claude running on a VPS from a vscode extension