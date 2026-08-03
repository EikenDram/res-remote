# Resilient Remote
Working with claude on remote server via resilient connection.

# Problem
I have dev machine with very poor internet - so when i tried working with claude there it kept constantly disconnecting and interrupting session, so i had to stop and send new prompt "continue" - working was impossible.

So i installed claude on the VPS i'm renting and tried the remote web claude session - but that used websocket to relay data between dev machine and VPS, and with poor internet it kept disconnecting and reconnecting - working was impossible. 

Next i installed Termius, mosh protocol on the VPS, and connected to a tmux session running claude - this finally worked.

But after working a lot I found these QoL issues:
- i have to tell claude to commit and push/pull all the time since i'm too lazy to type commands into another mosh session;
- when i type prompts in Termius it can get slow/unresponsive - i type something, then have to wait til it finally appears - not convenient;
- visually i prefer text in vscode claude extension to Termius terminal;
- scrolling is very inconvenient - page up/page down sends it to VPS that can be unresponsive - scrolling chat in vscode is much better; not to mention there're links to files i can click, better syntax highlight, etc;
- scrolling is straight up impossible on an android Termius client - swiping just moves the cursor in claude terminal, not scrolls the text above it.

This gave me an idea of making some sort of software system which would allow me to work with claude running on a remote server from a vscode extension via some kind of resilient connection.

# Architecture

We'll have server binary running on a VPS and updating itself/configuration from the github; it's job is to authenticate clients, manage git repositories and tmux sessions. It'll capture tmux panel for live view, and also stream clause session' json to clients.

